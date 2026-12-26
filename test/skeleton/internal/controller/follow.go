// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/engine"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/order"
)

// askTime is how long to wait before an engine that went away is asked again.
const askTime = time.Second

// follow tells the words of a container in the journal until it ends, and
// gives them to whoever waits for one. An engine that goes away and comes
// back is followed again from where it left.
func (c *Controller) follow(ctx context.Context, id string, since time.Time) <-chan order.Word {
	words := make(chan order.Word, 16)
	tell := func(event Event) {
		event.Container = id
		if err := c.journal.Write(event); err != nil {
			c.fail(err)
		}
	}
	hear := &ear{
		word: func(word order.Word) {
			tell(Event{What: Said, Word: &word})
			select {
			case words <- word:
			default: // Nobody waits for it. It is in the journal.
			}
		},
		tell: func(what string) { tell(Event{What: Said, Detail: what}) },
	}
	go func() {
		for ctx.Err() == nil {
			err := c.engine.Words(ctx, id, since, hear)
			since = time.Now()
			if found, look := c.engine.Container(ctx, id); engine.Gone(err) || engine.Gone(look) || look == nil && !found.Running {
				return
			}
			pause(ctx, askTime)
		}
	}()
	return words
}

func pause(ctx context.Context, long time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(long):
	}
}

// ready waits for a container to say that it is. If it ends before, its code
// is given back; what it said is in the journal.
func (c *Controller) ready(ctx context.Context, id string, words <-chan order.Word) (*int, error) {
	ctx, cancel := context.WithTimeout(ctx, readyTime)
	defer cancel()
	type end struct {
		code int
		err  error
	}
	ended := make(chan end, 1)
	go func() {
		code, err := c.engine.Wait(ctx, id)
		ended <- end{code, err}
	}()
	for {
		select {
		case word := <-words:
			if word.Word == order.Ready {
				return nil, nil
			}
		case e := <-ended:
			if e.err != nil {
				return nil, fmt.Errorf("wait for it to be ready: %w", e.err)
			}
			return &e.code, nil
		}
	}
}

// end waits for the end of a capsule, through every absence of the engine:
// an engine that does not answer says nothing about the job.
func (c *Controller) end(ctx context.Context, id string) (int, error) {
	for {
		code, err := c.engine.Wait(ctx, id)
		switch {
		case err == nil:
			return code, nil
		case ctx.Err() != nil:
			return 0, ctx.Err()
		case engine.Gone(err):
			return 0, fmt.Errorf("the capsule is not there any more: %w", err)
		}
		if err := c.journal.Write(Event{What: Lost, Container: id, Detail: err.Error()}); err != nil {
			return 0, err
		}
		for c.engine.Answers(ctx) != nil {
			if pause(ctx, askTime); ctx.Err() != nil {
				return 0, ctx.Err()
			}
		}
		if err := c.journal.Write(Event{What: Back, Container: id}); err != nil {
			return 0, err
		}
	}
}

// neighbour says how the gateway is, once the capsule ended.
func (c *Controller) neighbour(ctx context.Context) string {
	found, err := c.engine.Container(ctx, c.name("gateway"))
	switch {
	case err != nil:
		return fmt.Sprintf("the gateway is not known: %v", err)
	case found.Running:
		return "the gateway runs"
	}
	return fmt.Sprintf("the gateway ended with %d", found.Code)
}

var errUnsent = errors.New("the credential was never sent, so no job is lost")

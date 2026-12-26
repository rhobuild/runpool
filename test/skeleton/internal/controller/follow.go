// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	port "github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/engine"
)

const (
	// askTime is how long to wait before an engine that went away is asked again.
	askTime = time.Second
	// lastTime is how long the last words of a container that ended are waited for.
	lastTime = 10 * time.Second
)

// voice is what a container says while it is followed.
type voice struct {
	// words are for whoever waits for one. All of them are in the journal.
	words chan protocol.Word
	// silent is closed when the container ended and all that it said was read.
	silent chan struct{}
}

// follow tells the words of a container in the journal until it ends. begun says
// that a job may already be the one who speaks. An engine that goes away and comes
// back is followed again, without what the container said meanwhile.
func (c *Controller) follow(ctx context.Context, id string, since time.Time, begun bool) voice {
	v := voice{words: make(chan protocol.Word, 16), silent: make(chan struct{})}
	tell := func(event Event) {
		event.What, event.Container = Said, id
		if err := c.journal.Write(event); err != nil {
			c.fail(err)
		}
	}
	ear := protocol.NewEar(begun, func(word protocol.Word) {
		tell(Event{Word: &word})
		select {
		case v.words <- word:
		default: // Nobody waits for it.
		}
	}, func(remark protocol.Remark) { tell(Event{Detail: "dropped: " + remark.String()}) })
	go func() {
		defer close(v.silent)
		for ctx.Err() == nil {
			dropped, err := c.listenTo(ctx, id, since, ear)
			if dropped > 0 {
				tell(Event{Detail: fmt.Sprintf("dropped: %d bytes over the limits or in a line with no end", dropped)})
			}
			since = time.Now()
			if found, look := c.engine.Container(ctx, id); engine.Gone(err) || engine.Gone(look) || look == nil && !found.Running {
				return
			}
			pause(ctx, askTime)
		}
	}()
	return v
}

// listenTo gives an ear each line that a container writes, within the limits of a
// helper, until it ends or the engine goes away. It reads to the end whatever is
// written: a reader that stopped would stop the one who writes.
func (c *Controller) listenTo(ctx context.Context, id string, since time.Time, ear *protocol.Ear) (dropped int64, err error) {
	out, in := io.Pipe()
	defer func() { _ = out.Close() }() // It ends whoever still writes.
	go func() { _ = in.CloseWithError(c.engine.Words(ctx, id, since, in)) }()
	return port.Lines(out, port.Bound{Line: protocol.MaxLine, Bytes: protocol.MaxHeard, Every: protocol.HeardIn}, ear.Line)
}

func pause(ctx context.Context, long time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(long):
	}
}

// ready waits for a container to say that it is. If it ends before, its code
// is given back; what it said is in the journal.
func (c *Controller) ready(ctx context.Context, id string, said voice) (*int, error) {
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
		case word := <-said.words:
			if word.Word == protocol.Ready {
				return nil, nil
			}
		case e := <-ended:
			if e.err != nil {
				return nil, fmt.Errorf("wait for it to be ready: %w", e.err)
			}
			said.wait(ctx)
			return &e.code, nil
		}
	}
}

// wait is for a container that ended: why it did may be its last word, and nobody
// reads a journal after the end of the job.
func (v voice) wait(ctx context.Context) {
	select {
	case <-v.silent:
	case <-time.After(lastTime):
	case <-ctx.Done():
	}
}

// end waits for the end of a capsule, through every absence of the engine:
// an engine that does not answer says nothing about the job.
func (c *Controller) end(ctx context.Context, id string, said voice) (int, error) {
	for {
		code, err := c.engine.Wait(ctx, id)
		switch {
		case err == nil:
			said.wait(ctx)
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

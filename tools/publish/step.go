// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"time"
)

// A service that answers badly does so for some seconds. Three tries of a step that
// hangs in each of its parts end in half an hour, and the job has a limit above it.
const (
	tries      = 3
	pause      = 10 * time.Second
	lookLimit  = time.Minute
	writeLimit = 8 * time.Minute
)

// step is one of the six of a release.
type step struct {
	name string
	will string // what do does, for a rehearsal
	// look says whether the step is done. What is there and is not of this release is
	// an error.
	look func(context.Context) (bool, error)
	do   func(context.Context) error
}

// ask looks at a step, again when no answer came.
func (p *publication) ask(ctx context.Context, s step) (done bool, err error) {
	err = p.again(ctx, s, func(ctx context.Context) error {
		done, err = s.looked(ctx)
		return err
	})
	return done, err
}

// take does a step that is not done, and then looks again: the release goes on from
// what is there, and not from what a service said that it took. Each try begins with
// the look, so nothing is sent twice when only its answer was lost.
func (p *publication) take(ctx context.Context, s step) error {
	wrote := false
	if err := p.again(ctx, s, func(ctx context.Context) error {
		done, err := s.looked(ctx)
		if err != nil || done {
			return err
		}
		writing, cancel := context.WithTimeout(ctx, writeLimit)
		defer cancel()
		wrote = true
		if err := s.do(writing); err != nil {
			return err
		}
		if done, err = s.looked(ctx); err == nil && !done {
			err = late{errors.New("it was written, and it is not there yet")}
		}
		return err
	}); err != nil {
		return err
	}
	if wrote {
		p.say(s.name + ": done now")
	} else {
		p.say(s.name + ": it was there")
	}
	return nil
}

func (s step) looked(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, lookLimit)
	defer cancel()
	return s.look(ctx)
}

// again calls one until it ends well, three times at most, and only while its error is
// one that passes by itself.
func (p *publication) again(ctx context.Context, s step, one func(context.Context) error) error {
	for try := 1; ; try++ {
		err := one(ctx)
		switch {
		case err == nil:
			return nil
		case ctx.Err() != nil:
			return fmt.Errorf("%s: the job was stopped, and it goes on from here when it starts again: %w", s.name, err)
		case !passes(err):
			return fmt.Errorf("%s: %w", s.name, err)
		case try == tries:
			return fmt.Errorf("%s: it failed %d times, and it goes on from here when the job starts again: %w", s.name, tries, err)
		}
		p.say(fmt.Sprintf("%s: try %d of %d, and the next comes in %s: %v", s.name, try, tries, pause, err))
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
}

// late is what is not there yet and may come by itself.
type late struct{ error }

// Temporary says it in the words of the package net, as the errors of the registry do.
func (late) Temporary() bool { return true }

// passes says whether an error may go by itself: no whole answer came, or the service
// says that it cannot answer now.
func passes(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	if _, ok := errors.AsType[*url.Error](err); ok {
		return true
	}
	one, ok := errors.AsType[interface {
		error
		Temporary() bool
	}](err)
	return ok && one.Temporary()
}

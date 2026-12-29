// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"context"
	"fmt"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/runners"
)

const (
	// answers is how long the container engine has for a question.
	answers = 30 * time.Second
	// removes is how long it has to remove a container, a network, a volume or an image, which may have many files.
	removes = 10 * time.Minute
)

// limited is an engine with a time for each question, and for each thing that it ends or removes. One that
// gives no answer in it is engine.ErrUnavailable, so nobody waits as long for the next thing.
type limited struct{ engine.Engine }

func (e limited) Facts(ctx context.Context) (engine.Facts, error) { return asks(ctx, e.Engine.Facts) }

func (e limited) Owned(ctx context.Context, of engine.Owner) ([]engine.Object, error) {
	return asks(ctx, func(ctx context.Context) ([]engine.Object, error) { return e.Engine.Owned(ctx, of) })
}

func (e limited) Image(ctx context.Context, name string) (engine.Image, error) {
	return asks(ctx, func(ctx context.Context) (engine.Image, error) { return e.Engine.Image(ctx, name) })
}

func (e limited) Stop(ctx context.Context, id string) error {
	return e.does(ctx, runners.Stops, func(ctx context.Context) error { return e.Engine.Stop(ctx, id) })
}

func (e limited) Remove(ctx context.Context, o engine.Object) error {
	return e.does(ctx, removes, func(ctx context.Context) error { return e.Engine.Remove(ctx, o) })
}

func (e limited) RemoveImage(ctx context.Context, name string) error {
	return e.does(ctx, removes, func(ctx context.Context) error { return e.Engine.RemoveImage(ctx, name) })
}

// asks has an engine answer a question.
func asks[T any](ctx context.Context, question func(ctx context.Context) (T, error)) (T, error) {
	within, enough := context.WithTimeoutCause(ctx, answers, fmt.Errorf("%w: it did not answer in %s", engine.ErrUnavailable, answers))
	defer enough()
	answer, err := question(within)
	if err != nil && within.Err() != nil { // The engine tells the end of the time in words of its own.
		err = context.Cause(within)
	}
	return answer, err
}

// does has the engine end or remove something. When that takes too long, a question tells an engine that is
// slow with one thing from one that has gone silent.
func (e limited) does(ctx context.Context, limit time.Duration, what func(ctx context.Context) error) error {
	within, enough := context.WithTimeout(ctx, limit)
	defer enough()
	err := what(within)
	if err == nil || within.Err() == nil || ctx.Err() != nil {
		return err
	}
	if _, silent := e.Facts(ctx); silent != nil {
		return silent
	}
	return fmt.Errorf("it did not end in %s", limit)
}

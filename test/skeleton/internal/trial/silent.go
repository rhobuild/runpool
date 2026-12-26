// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package trial

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
)

// silent is a job whose credential never comes.
func (t *Trial) silent(ctx context.Context) error {
	const patience = 20
	r, err := t.start(ctx, controller.Task{
		Name: "silent", Image: runnerImage, Lane: "runpool-skeleton-silent", Silent: true,
		Patience: patience, Limit: 5 * 60, Plan: t.plan(job.Steps, ""),
	}, unlessStopped)
	if err != nil {
		return err
	}
	events, err := r.finish(ctx)
	seen, noErr := noOrder(events, patience*time.Second)
	return errors.Join(err, t.line(result.Of(result.NoOrder, seen, noErr)))
}

// silentAway is a capsule whose credential never comes, and that Docker leaves and finds
// again. With live-restore nobody closes its input then, so only its own time ends it.
func (t *Trial) silentAway(ctx context.Context) (string, error) {
	if err := t.LiveRestore(ctx, true); err != nil {
		return "", errors.Join(result.ErrNoControl, err)
	}
	return t.silentThrough(ctx, t.Restart)
}

func (t *Trial) silentThrough(ctx context.Context, away func(context.Context) error) (string, error) {
	const patience = 60
	r, err := t.start(ctx, controller.Task{
		Name: result.NoOrderAway, Image: runnerImage, Lane: "runpool-skeleton-" + result.NoOrderAway, Silent: true,
		Patience: patience, Limit: 5 * 60, Plan: t.plan(job.Steps, ""),
	}, always)
	if err != nil {
		return "", errors.Join(result.ErrNoControl, err)
	}
	var ready controller.Event
	_, readyErr := r.until(ctx, "a capsule that is ready", func(events []controller.Event) (ok bool) {
		ready, ok = word(events, protocol.Ready, time.Time{})
		return ok
	})
	if readyErr != nil {
		_, endErr := r.finish(ctx)
		return "", errors.Join(result.ErrNoControl, readyErr, endErr)
	}
	gone := time.Now()
	awayErr := away(ctx)
	back := time.Now()
	came, againErr := r.again(ctx, true, gone, returnTime)
	events, endErr := r.finish(ctx)
	if lost := errors.Join(awayErr, againErr, endErr); lost != nil {
		return "", errors.Join(result.ErrNoControl, lost)
	}
	// A controller that begins again takes away a capsule that got no credential.
	if _, began := controller.Find(events, controller.Resumed); began {
		return "", fmt.Errorf("%s: %w", came, result.ErrNoControl)
	}
	// The journal has the end of a capsule once Docker is back, however long ago it was.
	if late := back.Sub(ready.At); late > patience/2*time.Second {
		return "", fmt.Errorf("the capsule had waited %s when Docker was back, too long to tell when it ended: %w", late.Round(time.Millisecond), result.ErrNoControl)
	}
	seen, err := noOrder(events, patience*time.Second)
	return phrases(came, seen), err
}

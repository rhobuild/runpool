// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"
)

// Trial is what somebody tries on this machine with a runner of no scale set, as an image before a
// job begins in it, or the walls between two jobs.
type Trial struct {
	Profile string // as whose runner it is made. It has to have one, and a size as any runner has
	Size    Resources
	Image   Image // which the book has to have
	// Lasts is how long Run has. Nobody else has its room meanwhile.
	Lasts time.Duration
	// Spare has it take only room that is free beside all that waits here for its turn. With none it ends at
	// once with ErrNoRoom, so none is kept for it.
	Spare bool
	// Run makes on the machine what it needs of the runner, by the name of the runner, and leaves it
	// there. It has to come back soon after its context ends.
	Run func(ctx context.Context, r Runner) error
}

// ErrNoRoom is of a trial that takes only room to spare, when there is none.
var ErrNoRoom = errors.New("the machine has no room to spare for it")

// ErrStopped is of a trial that had not ended, or not begun, when the pool did.
var ErrStopped = errors.New("the controller stops")

// trial is one that Probe was given.
type trial struct {
	Trial
	seat  int64      // less than zero, as no row is, and more than that of whoever came before
	begun bool       // its row is written, or just being written
	left  error      // why whoever asked for it wants it no more
	said  chan error // what came of it, which is told once

	// These are of the loop alone, as those of a scale set.
	refused time.Time
	refusal error
	told    reasons
}

// Probe has a trial take its turn for the room of the machine, as a job that is here does, and gives
// what its Run says. It waits for no admission, since the machine may be open to no job before a
// trial shows that it works, and GitHub is never asked about it.
//
// Until there is room it waits, for as long as ctx lasts, but for one of Spare. What the machine has
// of the runner is removed after the answer, and what a controller that was killed left of one, by
// the next. The error has ErrOver in it when the book does not have the image, or retires it.
func (p *Pool) Probe(ctx context.Context, t Trial) error {
	if t.Profile == "" || t.Lasts <= 0 {
		return fmt.Errorf("a probe needs a profile and a time, and has %q and %s", t.Profile, t.Lasts)
	}
	if why := Never(t.Size, p.Whole, p.Reserve, p.Swap); why != "" {
		return fmt.Errorf("a probe of the profile %s can never run on this machine: %s", t.Profile, why)
	}
	one := &trial{Trial: t, said: make(chan error, 1)}
	one.Run = func(led context.Context, r Runner) error { return t.run(led, ctx, r) }
	p.queue(one)
	select {
	case err := <-one.said:
		return err
	case <-ctx.Done():
		p.leave(one, context.Cause(ctx))
		return <-one.said // One that goes on ends first, since Run may write what is of the caller.
	}
}

// run does what is tried for as long as its runner is led, whoever asked for it waits and its time
// lasts. The error of one that was cut says by which of them.
func (t Trial) run(led, asked context.Context, r Runner) error {
	ctx, enough := context.WithTimeoutCause(led, t.Lasts, fmt.Errorf("the probe did not end in %s", t.Lasts))
	defer enough()
	ctx, leave := context.WithCancelCause(ctx)
	defer leave(nil)
	defer context.AfterFunc(asked, func() { leave(context.Cause(asked)) })()
	err := t.Run(ctx, r)
	why := context.Cause(ctx)
	if led.Err() != nil {
		why = ErrStopped
	}
	if err == nil || why == nil || errors.Is(err, why) {
		return err
	}
	return fmt.Errorf("%w: %w", why, err)
}

func (p *Pool) queue(one *trial) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked++
	one.seat = math.MinInt64 + p.asked
	p.trials = append(p.trials, one)
	if p.over {
		p.answer(one, ErrStopped)
	}
	p.wake()
}

// leave ends a trial that waits for room. One that has begun is cut by its own context.
func (p *Pool) leave(one *trial, why error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if one.left = why; !one.begun {
		p.answer(one, one.never())
	}
}

// never is the answer of a trial that was left before it had a runner.
func (t *trial) never() error { return fmt.Errorf("the probe did not begin: %w", t.left) }

// answer ends a trial that has no runner, unless it was ended before. It is of whoever has the lock.
func (p *Pool) answer(one *trial, err error) {
	if i := slices.Index(p.trials, one); i >= 0 {
		p.trials = slices.Delete(p.trials, i, i+1)
		one.said <- err
		p.wake() // Its turn is over.
	}
}

// spared is what is free beside all that waits here for its turn.
func spared(now time.Time, free Resources, askers []Asker) Resources {
	for _, a := range askers {
		if a.Open && !a.Held && a.here(now) {
			for range a.Needed {
				free = free.less(a.Size)
			}
		}
	}
	return free
}

// end lets go of the trials that wait, and of any that comes later.
func (p *Pool) end() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.over = true
	for len(p.trials) > 0 {
		p.answer(p.trials[0], ErrStopped)
	}
}

// begin gives a trial its runner, and somebody who leads it. It is asked again a while after a book
// that refused, but for a refusal that would come each time.
func (p *Pool) begin(ctx context.Context, one *trial, lead func(do func(ctx, writing context.Context))) {
	p.mu.Lock()
	one.begun = slices.Contains(p.trials, one) // Or it was left since the room was shared.
	p.mu.Unlock()
	if !one.begun {
		return
	}
	r, err := p.add(ctx, Runner{Profile: one.Profile, Image: one.Image, Size: one.Size, Purpose: Probe})
	if err != nil {
		one.refused, one.refusal = time.Now(), err
		p.warn(ctx, &one.told, err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case err == nil:
		p.trials = slices.DeleteFunc(p.trials, func(t *trial) bool { return t == one })
		lead(func(ctx, writing context.Context) {
			p.probes.try(ctx, writing, r, func(ctx context.Context, r Runner) { one.said <- one.Run(ctx, r) })
		})
	case errors.Is(err, ErrOver):
		p.answer(one, err)
	case one.left != nil:
		p.answer(one, one.never())
	default:
		one.begun = false
	}
}

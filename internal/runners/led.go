// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"sync"
	"time"
)

// led is one runner while a Life leads it.
type led struct {
	Runner
	starts      bool // this controller makes it
	ready, busy *event
	until       chan time.Time // when its order ends, once it has one, and its time after a closed job
	take        chan struct{}  // it is to be taken back

	// Each of these has one writer, and is read once that one is over.
	asked bool      // GitHub was asked for it
	left  bool      // GitHub said that it has it no more
	taken bool      // it was taken back, unless it turns out to have a job
	freed time.Time // when GitHub was last asked to let it go

	mu      sync.Mutex
	ordered bool      // it may have its credential
	dropped bool      // it gets none any more
	closed  time.Time // since when GitHub has its job no more
}

// outlives is how long a runner may go on after GitHub closed its job.
const outlives = 10 * time.Minute

func lead(r Runner) *led {
	one := &led{Runner: r, ready: newEvent(), busy: newEvent(), until: make(chan time.Time, 2), take: make(chan struct{})}
	one.asked, one.left = r.State != Creating && r.Purpose == Job, !r.Left.IsZero()
	if r.State != Ordered {
		return one
	}
	one.ordered = true
	one.until <- r.Deadline
	if !r.Settled.IsZero() {
		one.close(r.Settled)
	}
	if !r.Busy.IsZero() {
		one.busy.come()
	}
	return one
}

// give lets a runner have its order, unless it was dropped.
func (one *led) give(number int64) bool {
	one.mu.Lock()
	defer one.mu.Unlock()
	one.Number = number
	one.ordered = !one.dropped
	return one.ordered
}

// withhold is of an order that was not written down, so it did not leave.
func (one *led) withhold() {
	one.mu.Lock()
	defer one.mu.Unlock()
	one.ordered = false
}

// drop takes back a runner with no order, which gets none any more. Of one that has it,
// it gives GitHub's number.
func (one *led) drop() (number int64, dropped bool) {
	one.mu.Lock()
	defer one.mu.Unlock()
	one.dropped = !one.ordered
	return one.Number, one.dropped
}

func (one *led) isDropped() bool {
	one.mu.Lock()
	defer one.mu.Unlock()
	return one.dropped
}

func (one *led) hasOrder() bool {
	one.mu.Lock()
	defer one.mu.Unlock()
	return one.ordered
}

// close is of a job that GitHub closed. It may be told again, and the first time counts.
func (one *led) close(at time.Time) {
	one.mu.Lock()
	defer one.mu.Unlock()
	if one.closed.IsZero() {
		one.closed = at
		one.until <- at.Add(outlives)
	}
}

// hadJob is of a runner that said so, or whose job GitHub closed.
func (one *led) hadJob() bool {
	one.mu.Lock()
	defer one.mu.Unlock()
	return one.busy.came() || !one.closed.IsZero()
}

// stops says when a runner is stopped, and why.
func (one *led) stops() (at time.Time, outcome string) {
	one.mu.Lock()
	defer one.mu.Unlock()
	if at = one.closed.Add(outlives); !one.closed.IsZero() && at.Before(one.Deadline) {
		return at, JobClosed
	}
	return one.Deadline, TimedOut
}

// end is how a runner ended. One that this controller did not hear from its start on may
// have had a job. The machine says when it ended, since its time may be over by now though
// it ended before. One that was taken back goes on when it says that it has a job, and not
// when GitHub says that its job is closed.
func (one *led) end(exit Exit, err error) End {
	worked, ordered := one.hadJob(), one.hasOrder()
	at, why := one.stops()
	e := End{NoJob: !ordered || one.starts && err == nil && !worked}
	if err == nil {
		e.Exit = &exit.Code
	}
	switch {
	case ordered && err == nil && !exit.At.Before(at):
		e.Outcome = why
	case one.taken && !one.busy.came():
		e.Outcome = TakenBack
	}
	return e
}

// event is something that comes about once, however often it is told.
type event struct {
	once sync.Once
	is   chan struct{}
}

func newEvent() *event { return &event{is: make(chan struct{})} }

func (e *event) come() { e.once.Do(func() { close(e.is) }) }

func (e *event) came() bool {
	select {
	case <-e.is:
		return true
	default:
		return false
	}
}

// then does something once the event comes about, and nothing if it has not when the
// context ends.
func (e *event) then(ctx context.Context, do func()) {
	select {
	case <-e.is:
	case <-ctx.Done():
	}
	if e.came() {
		do()
	}
}

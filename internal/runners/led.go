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
	until       chan time.Time // when its order ends, once it has one
	take        chan struct{}  // it is to be taken back

	// Each of these has one writer, and is read once that one is over.
	asked bool // GitHub was asked for it
	left  bool // GitHub said that it has it no more
	taken bool // it was taken back, unless it turns out to have a job

	mu      sync.Mutex
	ordered bool // it may have its credential
	dropped bool // it gets none any more
}

func lead(r Runner) *led {
	one := &led{Runner: r, ready: newEvent(), busy: newEvent(), until: make(chan time.Time, 1), take: make(chan struct{})}
	one.asked, one.left = r.State != Creating && r.Purpose == Job, !r.Left.IsZero()
	if r.State != Ordered {
		return one
	}
	one.ordered = true
	one.until <- r.Deadline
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

// end is how a runner ended. One that this controller did not hear from its start on may
// have had a job. The machine says when it ended, since its time may be over by now though
// it ended before.
func (one *led) end(exit Exit, err error) End {
	worked, ordered := one.busy.came(), one.hasOrder()
	e := End{NoJob: !ordered || one.starts && err == nil && !worked}
	if err == nil {
		e.Exit = &exit.Code
	}
	switch {
	case ordered && err == nil && !exit.At.Before(one.Deadline):
		e.Outcome = TimedOut
	case one.taken && !worked:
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

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"sync"
	"time"
)

// led is one runner while a Life leads it.
type led struct {
	Runner
	starts  bool                          // this controller makes it
	lasts   time.Duration                 // how long it has once it is registered, when this controller makes it
	try     func(context.Context, Runner) // what is done with it instead, when it is of a Trial
	busy    *event                        // it has a job
	refused *event                        // the book refused a step of it once it had finished
	absent  *event                        // GitHub has no such runner, as it says or as the row does
	until   chan time.Time                // when its stop is due, told once it is registered, and the end of its time after GitHub completed its job
	excess  chan struct{}                 // it is one too many
	written written

	// Each of these has one writer, and is read once that one is over.
	started    bool      // the machine started it, and asked for its credential
	asked      bool      // GitHub was asked for it
	scaledDown bool      // it was, unless it turns out to have a job
	freed      time.Time // when GitHub was last asked to let it go

	mu          sync.Mutex
	registered  bool      // it may have its credential
	dropped     bool      // it gets none any more
	completedAt time.Time // since when GitHub has its job no more
	ended       *End      // how it finished, which its row may not say yet
}

// outlives is how long a runner may go on after GitHub completed its job.
const outlives = 10 * time.Minute

func lead(r Runner) *led {
	one := &led{Runner: r, busy: newEvent(), refused: newEvent(), absent: newEvent(),
		until: make(chan time.Time, 2), excess: make(chan struct{})}
	one.asked = r.State != Creating && r.Purpose == Job
	if !r.AbsentAtGitHubSince.IsZero() {
		one.absent.come()
	}
	if r.State != Registered {
		return one
	}
	one.registered = true
	one.until <- r.StopDueAt
	if !r.AbsentFromAssignedJobsSince.IsZero() {
		one.complete(r.AbsentFromAssignedJobsSince)
	}
	if !r.FirstBusyAt.IsZero() {
		one.busy.come()
	}
	return one
}

// give lets a runner have its credential, unless it was dropped.
func (one *led) give(githubID int64) bool {
	one.mu.Lock()
	defer one.mu.Unlock()
	one.GitHubID = githubID
	one.registered = !one.dropped
	return one.registered
}

// withhold is of a credential that did not leave, since that was not written down.
func (one *led) withhold() {
	one.mu.Lock()
	defer one.mu.Unlock()
	one.registered = false
}

// drop ends a runner that has no credential yet, and gets none any more. Of one that
// has it, it gives GitHub's id.
func (one *led) drop() (githubID int64, dropped bool) {
	one.mu.Lock()
	defer one.mu.Unlock()
	one.dropped = !one.registered
	return one.GitHubID, one.dropped
}

func (one *led) isDropped() bool {
	one.mu.Lock()
	defer one.mu.Unlock()
	return one.dropped
}

func (one *led) isRegistered() bool {
	one.mu.Lock()
	defer one.mu.Unlock()
	return one.registered
}

// complete is of a job that GitHub completed. It may be told again, and the first time counts.
func (one *led) complete(at time.Time) {
	one.mu.Lock()
	defer one.mu.Unlock()
	if one.completedAt.IsZero() {
		one.completedAt = at
		one.until <- at.Add(outlives)
	}
}

// hadJob is of a runner that said so, or whose job GitHub completed.
func (one *led) hadJob() bool {
	one.mu.Lock()
	defer one.mu.Unlock()
	return one.busy.came() || !one.completedAt.IsZero()
}

// stops says when a runner is stopped, and why.
func (one *led) stops() (at time.Time, reason string) {
	one.mu.Lock()
	defer one.mu.Unlock()
	if at = one.completedAt.Add(outlives); !one.completedAt.IsZero() && at.Before(one.StopDueAt) {
		return at, JobCompleted
	}
	return one.StopDueAt, JobTimeout
}

// end is how a runner finished. One that this controller did not hear from its start on may
// have had a job. The machine says when it ended, since its time may be over by now though
// it ended before. One that was scaled down goes on when it says that it has a job, and not
// when GitHub says that its job is completed.
func (one *led) end(exit Exit, err error) End {
	worked, registered := one.hadJob(), one.isRegistered()
	at, reason := one.stops()
	e := End{At: time.Now().Truncate(tick), NoJob: !registered || one.starts && err == nil && !worked, Started: one.started}
	if err == nil {
		e.ExitCode = &exit.Code
	}
	switch {
	case registered && err == nil && !exit.At.Before(at):
		e.StopReason = reason
	case one.scaledDown && !one.busy.came():
		e.StopReason = ScaledDown
	}
	return e
}

func (one *led) finish(end End) {
	one.mu.Lock()
	defer one.mu.Unlock()
	one.ended = &end
}

// finished is how a runner finished, or nil.
func (one *led) finished() *End {
	one.mu.Lock()
	defer one.mu.Unlock()
	return one.ended
}

// known gives a runner as it is, though its row may not say yet that it finished. The count would
// take it for one that may have the job that came since, and nobody would start. Of a runner that
// nobody leads, which is nil, the row says all.
func (one *led) known(r Runner) Runner {
	if one == nil || r.State == Finished || r.State == Removed {
		return r
	}
	if end := one.finished(); end != nil {
		r.State, r.FinishedAt = Finished, end.At
		if end.NoJob && r.FirstBusyAt.IsZero() && r.AbsentFromAssignedJobsSince.IsZero() {
			r.AbsentFromAssignedJobsSince = end.At
		}
	}
	return r
}

// heard reads in what the book answered whether it refuses a runner that finished. One that gave no
// answer in its time may only be slow, since all the runners of a machine ask it at once.
func (one *led) heard(err error) error {
	if err != nil && !errors.Is(err, context.DeadlineExceeded) && one.finished() != nil {
		one.refused.come()
	}
	return err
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

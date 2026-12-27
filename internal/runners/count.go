// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"cmp"
	"slices"
	"time"
)

const (
	// lags is how long what GitHub says is taken to be behind what happened
	// here: a job that ended may still be in its number, and one that is in its
	// number may not have reached the runner that waits for it. How long it is
	// has not been measured.
	lags = 60 * time.Second
	// ahead is how long before its runner is seen to finish GitHub may know that a
	// job is over: the runner says so first, and then its containers stop. The
	// job that comes next may be in a number of that time.
	ahead = 15 * time.Second
	// idleLimit is how long a runner waits for a job once it is registered.
	idleLimit = 2 * time.Minute
	// tick is the shortest time between two moments that the store tells apart.
	tick = time.Millisecond
)

// Number is how many jobs GitHub said that a scale set has, those that run
// among them, and when it said so. A message brings a new one, whatever it is.
type Number struct {
	AssignedJobs int
	CountedAt    time.Time
}

// Opened takes the number that the opening of a session says, but for none:
// GitHub may say there that a set with jobs has none. A lower one is taken, or
// the jobs that it says would be as old as the number before it.
func (n Number) Opened(assigned int, at time.Time) Number {
	if assigned == 0 && n.AssignedJobs > 0 {
		return n
	}
	return Number{AssignedJobs: assigned, CountedAt: at}
}

// Shown takes what a runner showed that was idle until its limit: GitHub gives
// a job that waits to any idle runner, so there are no more jobs than busy
// runners. It says nothing of a number that has just come.
func (n Number) Shown(busy int, at time.Time) Number {
	if n.AssignedJobs <= busy || at.Sub(n.CountedAt) < lags {
		return n
	}
	return Number{AssignedJobs: busy, CountedAt: at}
}

// Tally is what the runners of a scale set are, beside its number.
type Tally struct {
	// Live are the runners that have a job or may take one, and Busy those of
	// them that have it.
	Live, Busy int
	// StillCounted are those that finished and whose job may still be in the number.
	StillCounted int
	// Needed is how many to start. Due is when time alone makes it more, and zero
	// if it never does: until then a job may be here that this count hides.
	Needed int
	Due    time.Time
	// UncountedBefore is a moment: who finished before it counts no more, and the
	// store is told so.
	UncountedBefore time.Time
	// Excess are the runners that are too many, in this order. GitHub is asked first,
	// since each of them may have just taken a job.
	Excess []int64
	// Again is when time alone changes this answer, and zero if it never does.
	Again time.Time
}

// Count holds the runners of one scale set against its number.
//
// A runner that finished is subtracted until a minute has passed, and for longer
// while the number is older than its end. With the minute alone, that number
// would start a runner for a job that is over. With the number alone, the job
// that it brought would wait for another message, and none has to come. A number
// of the last moments before the end is not older: GitHub may have known the end
// already, and given the next job.
//
// One whose job GitHub counts no more counts for nothing, also while it goes on:
// GitHub completed its job, and gives it no other.
func Count(now time.Time, said Number, set []Runner) Tally {
	t := Tally{UncountedBefore: now.Add(-lags)}
	heard := said.CountedAt.Add(ahead)
	if heard.Before(t.UncountedBefore) {
		t.UncountedBefore = heard
	}
	var idle []Runner
	var finished []time.Time
	for _, r := range set {
		if r.Purpose != Job || !r.AbsentFromAssignedJobsSince.IsZero() {
			continue
		}
		switch r.State {
		case Creating, Provisioned, Registered:
			t.Live++
			if r.FirstBusyAt.IsZero() {
				idle = append(idle, r)
			} else {
				t.Busy++
			}
		case Finished, Removed:
			// An end that is to come is of a clock that was put back. It would hide
			// a job until that time comes again.
			if r.FinishedAt.Before(t.UncountedBefore) || r.FinishedAt.After(now.Add(lags)) {
				continue
			}
			t.StillCounted++
			if r.FinishedAt.Before(heard) {
				finished = append(finished, r.FinishedAt.Add(lags+tick))
				t.Again = sooner(t.Again, r.FinishedAt.Add(lags+tick))
			}
		}
	}
	t.Needed = max(0, said.AssignedJobs-t.Live-t.StillCounted)
	slices.SortFunc(finished, time.Time.Compare)
	if hides := max(0, t.Live+t.StillCounted-said.AssignedJobs); hides < len(finished) {
		t.Due = finished[hides]
	}
	t.excess(now, said, idle)
	return t
}

// excess chooses the idle runners that are too many: each one that waited until
// its limit, and as many as there are over the number. Those that finished and are
// still counted are not held against the live ones, since the job that keeps the
// number up may be waiting for one of these.
func (t *Tally) excess(now time.Time, said Number, idle []Runner) {
	// One that is not registered has no job to lose, and an older one is registered sooner.
	slices.SortFunc(idle, func(a, b Runner) int {
		return cmp.Or(cmp.Compare(registered(a), registered(b)), cmp.Compare(b.ID, a.ID))
	})
	waited := func(r Runner) bool { return r.State == Registered && now.Sub(r.RegisteredAt) >= idleLimit }
	over := t.Live - said.AssignedJobs
	for _, r := range idle {
		if waited(r) {
			over--
		}
	}
	for _, r := range idle {
		switch {
		case waited(r):
			t.Excess = append(t.Excess, r.ID)
		case over > 0:
			over--
			t.Excess = append(t.Excess, r.ID)
		case r.State == Registered:
			t.Again = sooner(t.Again, r.RegisteredAt.Add(idleLimit))
		}
	}
}

// registered is 1 for a runner that may have a job, and 0 for one that cannot.
func registered(r Runner) int {
	if r.State == Registered {
		return 1
	}
	return 0
}

// sooner is the first of two moments, of which the one until now may be none.
func sooner(until, at time.Time) time.Time {
	if until.IsZero() || at.Before(until) {
		return at
	}
	return until
}

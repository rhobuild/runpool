// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"cmp"
	"slices"
	"time"
)

const (
	// settles is how long what GitHub says is taken to be behind what happened
	// here: a job that ended may still be in its number, and one that is in its
	// number may not have reached the runner that waits for it. How long it is
	// has not been measured.
	settles = 60 * time.Second
	// ahead is how long before its runner is seen to end GitHub may know that a
	// job is over: the runner says so first, and then its containers stop. The
	// job that comes next may be in a number of that time.
	ahead = 15 * time.Second
	// idleLimit is how long a runner waits for a job after its order.
	idleLimit = 2 * time.Minute
	// tick is the shortest time between two moments that the store tells apart.
	tick = time.Millisecond
)

// Number is how many jobs GitHub said that a scale set has, those that run
// among them, and when it said so. A message brings a new one, whatever it is.
type Number struct {
	Assigned int
	At       time.Time
}

// Opened takes the number that the opening of a session says, but for none:
// GitHub may say there that a set with jobs has none. A lower one is taken, or
// the jobs that it says would be as old as the number before it.
func (n Number) Opened(assigned int, at time.Time) Number {
	if assigned == 0 && n.Assigned > 0 {
		return n
	}
	return Number{Assigned: assigned, At: at}
}

// Proved takes what a runner showed that was idle until its limit: GitHub gives
// a job that waits to any idle runner, so there are no more jobs than busy
// runners. It says nothing of a number that has just come.
func (n Number) Proved(busy int, at time.Time) Number {
	if n.Assigned <= busy || at.Sub(n.At) < settles {
		return n
	}
	return Number{Assigned: busy, At: at}
}

// Tally is what the runners of a scale set are, beside its number.
type Tally struct {
	// Live are the runners that have a job or may take one, and Busy those of
	// them that have it.
	Live, Busy int
	// Settling are those that ended and whose job may still be in the number.
	Settling int
	// Needed is how many to start. Due is when time alone makes it more, and zero
	// if it never does: until then a job may be here that this count hides.
	Needed int
	Due    time.Time
	// Settle is a moment: who ended before it counts no more, and the store is
	// told so.
	Settle time.Time
	// Back are the runners to take back, in this order. GitHub is asked first,
	// since each of them may have just taken a job.
	Back []int64
	// Again is when time alone changes this answer, and zero if it never does.
	Again time.Time
}

// Count holds the runners of one scale set against its number.
//
// A runner that ended is subtracted until a minute has passed, and for longer
// while the number is older than its end. With the minute alone, that number
// would start a runner for a job that is over. With the number alone, the job
// that it brought would wait for another message, and none has to come. A number
// of the last moments before the end is not older: GitHub may have known the end
// already, and given the next job.
//
// One that has settled counts for nothing, also while it goes on: GitHub closed its
// job, and gives it no other.
func Count(now time.Time, said Number, set []Runner) Tally {
	t := Tally{Settle: now.Add(-settles)}
	heard := said.At.Add(ahead)
	if heard.Before(t.Settle) {
		t.Settle = heard
	}
	var idle []Runner
	var ended []time.Time
	for _, r := range set {
		if r.Purpose != Job || !r.Settled.IsZero() {
			continue
		}
		switch r.State {
		case Creating, Ready, Ordered:
			t.Live++
			if r.Busy.IsZero() {
				idle = append(idle, r)
			} else {
				t.Busy++
			}
		case Ended, Gone:
			// An end that is to come is of a clock that was put back. It would hide
			// a job until that time comes again.
			if r.Ended.Before(t.Settle) || r.Ended.After(now.Add(settles)) {
				continue
			}
			t.Settling++
			if r.Ended.Before(heard) {
				ended = append(ended, r.Ended.Add(settles+tick))
				t.Again = sooner(t.Again, r.Ended.Add(settles+tick))
			}
		}
	}
	t.Needed = max(0, said.Assigned-t.Live-t.Settling)
	slices.SortFunc(ended, time.Time.Compare)
	if hides := max(0, t.Live+t.Settling-said.Assigned); hides < len(ended) {
		t.Due = ended[hides]
	}
	t.back(now, said, idle)
	return t
}

// back chooses the idle runners that are too many: each one that waited until
// its limit, and as many as there are over the number. Those that are settling
// are not held against the live ones, since the job that keeps the number up
// may be waiting for one of these.
func (t *Tally) back(now time.Time, said Number, idle []Runner) {
	// One with no order has no job to lose, and an older one is nearer to its.
	slices.SortFunc(idle, func(a, b Runner) int {
		return cmp.Or(cmp.Compare(ordered(a), ordered(b)), cmp.Compare(b.ID, a.ID))
	})
	waited := func(r Runner) bool { return r.State == Ordered && now.Sub(r.Ordered) >= idleLimit }
	over := t.Live - said.Assigned
	for _, r := range idle {
		if waited(r) {
			over--
		}
	}
	for _, r := range idle {
		switch {
		case waited(r):
			t.Back = append(t.Back, r.ID)
		case over > 0:
			over--
			t.Back = append(t.Back, r.ID)
		case r.State == Ordered:
			t.Again = sooner(t.Again, r.Ordered.Add(idleLimit))
		}
	}
}

// ordered is 1 for a runner that may have a job, and 0 for one that cannot.
func ordered(r Runner) int {
	if r.State == Ordered {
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

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"
)

// life is one scale set with its jobs at GitHub, led by the count alone. It
// acts at once on what the count says, so what goes wrong is the count's.
type life struct {
	*testing.T
	now  time.Time
	said Number
	set  []Runner
	last int64
	// waits are the jobs with no runner, by when they came, and longest is the
	// most that one waited.
	waits   []time.Time
	longest time.Duration
	// behind are the jobs that ended and that GitHub still counts for a time,
	// and misled how many of them were in a number that the count takes for new.
	behind []behind
	misled int
	// finishes has the runners whose job is over at GitHub, and when they finish.
	finishes map[int64]time.Time
	// boots are the runners that will be registered, and when.
	boots map[int64]time.Time
	// started counts the runners, and idle those that went with no job.
	started, idle int
}

type behind struct {
	until time.Time
	told  bool
}

func newLife(t *testing.T) *life {
	return &life{T: t, now: at(0), boots: map[int64]time.Time{}, finishes: map[int64]time.Time{}}
}

// assigned is what GitHub would say now.
func (l *life) assigned() int {
	l.behind = slices.DeleteFunc(l.behind, func(b behind) bool { return !b.until.After(l.now) })
	n := len(l.waits) + len(l.behind)
	for _, r := range l.set {
		if l.works(r) {
			n++
		}
	}
	return n
}

// works reports whether a runner has a job that goes on.
func (l *life) works(r Runner) bool {
	_, finishes := l.finishes[r.ID]
	return r.State == Registered && !r.FirstBusyAt.IsZero() && !finishes
}

// message brings the number of the assigned jobs.
func (l *life) message() {
	l.said = Number{AssignedJobs: l.assigned(), CountedAt: l.now}
	for i := range l.behind {
		if b := &l.behind[i]; !b.told {
			b.told = true
			l.misled++
		}
	}
}

// over ends the job of a runner, which GitHub still counts for a time. The
// runner is seen to finish after another.
func (l *life) over(i int, counted, seen time.Duration) {
	l.finishes[l.set[i].ID] = l.now.Add(seen)
	b := behind{until: l.now.Add(counted), told: l.now.Add(seen).Sub(l.said.CountedAt) < ahead}
	if b.told {
		l.misled++
	}
	l.behind = append(l.behind, b)
}

// end ends a runner.
func (l *life) end(i int) {
	r := &l.set[i]
	delete(l.finishes, r.ID)
	r.State, r.FinishedAt = Removed, l.now
	if r.FirstBusyAt.IsZero() {
		r.AbsentFromAssignedJobsSince = l.now
		l.idle++
	}
}

func (l *life) at(id int64) int {
	return slices.IndexFunc(l.set, func(r Runner) bool { return r.ID == id })
}

// settle gives the jobs that wait to the idle runners, and does what the count
// says until it says nothing more. It gives when to look again.
func (l *life) settle() time.Time {
	l.Helper()
	for range 20 {
		for i := range l.set {
			r := &l.set[i]
			if seen, ok := l.finishes[r.ID]; ok && !seen.After(l.now) {
				l.end(i)
			}
			if ready, ok := l.boots[r.ID]; ok && !ready.After(l.now) {
				delete(l.boots, r.ID)
				r.State, r.RegisteredAt = Registered, l.now
			}
			if len(l.waits) > 0 && r.State == Registered && r.FirstBusyAt.IsZero() {
				r.FirstBusyAt = l.now
				l.longest = max(l.longest, l.now.Sub(l.waits[0]))
				l.waits = l.waits[1:]
			}
		}
		c := Count(l.now, l.said, l.set)
		l.judge(c)
		for i := range l.set {
			if r := &l.set[i]; r.State == Removed && r.AbsentFromAssignedJobsSince.IsZero() && r.FinishedAt.Before(c.UncountedBefore) {
				r.AbsentFromAssignedJobsSince = l.now
			}
		}
		if told := Count(l.now, l.said, l.set); told.StillCounted != c.StillCounted || told.Needed != c.Needed {
			l.Fatalf("at %s the count is %+v, and %+v once the store wrote whom it named", l.now, c, told)
		}
		for _, id := range c.Excess {
			r := l.set[l.at(id)]
			delete(l.boots, id)
			l.end(l.at(id))
			if r.State == Registered && l.now.Sub(r.RegisteredAt) >= idleLimit {
				l.said = l.said.Shown(c.Busy, l.now)
			}
		}
		for range c.Needed {
			l.last++
			l.started++
			l.set = append(l.set, Runner{ID: l.last, Purpose: Job, State: Creating})
			l.boots[l.last] = l.now.Add(8 * time.Second)
		}
		if len(c.Excess)+c.Needed == 0 {
			next := c.Again
			for _, ready := range l.boots {
				next = sooner(next, ready)
			}
			for _, seen := range l.finishes {
				next = sooner(next, seen)
			}
			return next
		}
	}
	l.Fatalf("at %s the count asks for something more each time: %+v", l.now, l.said)
	return time.Time{}
}

// judge holds what is true of every count.
func (l *life) judge(c Tally) {
	l.Helper()
	if c.Needed > 0 && c.Live+c.StillCounted+c.Needed != l.said.AssignedJobs {
		l.Fatalf("at %s, with %+v: %+v starts more than the number", l.now, l.said, c)
	}
	for _, id := range c.Excess {
		if r := l.set[l.at(id)]; !r.FirstBusyAt.IsZero() || r.State == Removed {
			l.Fatalf("at %s, with %+v: %+v scales down %+v", l.now, l.said, c, r)
		}
	}
	if !c.Again.IsZero() && !c.Again.After(l.now) {
		l.Fatalf("at %s: %+v looks again at a moment that is over", l.now, c)
	}
}

// rest lets time go by with no message, and looks only when the count asked.
func (l *life) rest(until time.Time) {
	l.Helper()
	for {
		next := l.settle()
		if next.IsZero() || next.After(until) {
			l.now = until
			return
		}
		l.now = next
	}
}

func (l *life) live() int { return Count(l.now, l.said, l.set).Live }

// TestAStaleNumberStartsOneRunnerAndNotOneEachTwoMinutes: a job was cancelled
// while the set announced nothing, so no message says that it went.
func TestAStaleNumberStartsOneRunnerAndNotOneEachTwoMinutes(t *testing.T) {
	t.Run("a set with nothing else", func(t *testing.T) {
		l := newLife(t)
		l.said = Number{AssignedJobs: 1, CountedAt: l.now}
		l.rest(at(3600))
		if l.started != 1 || l.live() != 0 {
			t.Errorf("in an hour %d runners were started, and %d are there; want one, which has finished", l.started, l.live())
		}
	})
	t.Run("another job ends meanwhile", func(t *testing.T) {
		l := newLife(t)
		l.last, l.set = 1, []Runner{working(1, -10)}
		l.said = Number{AssignedJobs: 2, CountedAt: l.now}
		l.rest(at(90))
		l.over(0, 0, 0)
		l.rest(at(3600))
		if l.started != 1 || l.live() != 0 {
			t.Errorf("in an hour %d runners were started, and %d are there; want one, which has finished", l.started, l.live())
		}
	})
}

// TestADrawnLifeServesEveryJob draws the lives of a set: jobs that come, end and
// are cancelled, sometimes with nobody told, a number that is behind for up to a
// minute, and runners that are seen to finish up to 14 s after their jobs. When it
// is quiet each job has had its runner, and nothing is left. A runner that found
// no job is owed to a job that was cancelled, or to one that had ended and was
// still in a number.
func TestADrawnLifeServesEveryJob(t *testing.T) {
	for seed := range uint64(300) {
		draw := rand.New(rand.NewPCG(0x72756e6e657273, seed))
		l := newLife(t)
		jobs, cancelled, ended := 0, 0, 0
		for range 60 {
			l.rest(l.now.Add(time.Duration(draw.IntN(40_000)) * time.Millisecond))
			working := slices.IndexFunc(l.set, l.works)
			switch what := draw.IntN(10); {
			case what < 5:
				jobs++
				l.waits = append(l.waits, l.now)
				l.message()
			case what < 8 && working >= 0:
				ended++
				l.over(working, time.Duration(draw.IntN(60_000))*time.Millisecond, time.Duration(draw.IntN(14_000))*time.Millisecond)
			case what == 8 && len(l.waits) > 0:
				cancelled++
				l.waits = l.waits[1:]
				if draw.IntN(2) == 0 {
					l.message()
				}
			}
		}
		for {
			l.rest(l.now.Add(10 * time.Minute))
			working := slices.IndexFunc(l.set, l.works)
			if working < 0 {
				break
			}
			ended++
			l.over(working, 30*time.Second, 5*time.Second)
		}
		if len(l.waits) > 0 || ended != jobs-cancelled || l.live() != 0 {
			t.Fatalf("seed %d: of %d jobs %d ended and %d were cancelled; %d wait, and %d runners are there",
				seed, jobs, ended, cancelled, len(l.waits), l.live())
		}
		if l.idle > cancelled+l.misled {
			t.Fatalf("seed %d: %d runners found no job, of %d; %d jobs were cancelled, and %d that had ended were in the number", seed, l.idle, l.started, cancelled, l.misled)
		}
		if most := lags + 30*time.Second; l.longest > most {
			t.Fatalf("seed %d: a job waited %s for its runner; want no more than %s", seed, l.longest, most)
		}
	}
}

// drawnSet is any state in which a set may be found, in whole seconds.
func drawnSet(draw *rand.Rand, now int) (Number, []Runner) {
	ago := func() time.Time { return at(now - draw.IntN(200)) }
	said := Number{AssignedJobs: draw.IntN(7), CountedAt: ago()}
	var set []Runner
	for id := range int64(draw.IntN(8)) {
		r := Runner{ID: id + 1, Purpose: Job, State: []State{Creating, Provisioned, Registered, Finished, Removed}[draw.IntN(5)]}
		if draw.IntN(8) == 0 {
			r.Purpose = Probe
		}
		switch r.State {
		case Creating, Provisioned:
		case Registered:
			if r.RegisteredAt = ago(); draw.IntN(2) == 0 {
				r.FirstBusyAt = r.RegisteredAt
			}
		case Finished, Removed:
			if r.FinishedAt = ago(); draw.IntN(3) == 0 {
				r.AbsentFromAssignedJobsSince = r.FinishedAt
			}
		}
		set = append(set, r)
	}
	return said, set
}

// TestTheSameStateHasTheSameAnswer, in whatever order its rows come. Time alone
// changes nothing of it before the moment that the answer names, and something
// at that moment.
func TestTheSameStateHasTheSameAnswer(t *testing.T) {
	draw := rand.New(rand.NewPCG(0x72756e6e657273, 0x7374617465))
	const now = 1000
	same := func(a, b Tally) bool {
		a.UncountedBefore, b.UncountedBefore = time.Time{}, time.Time{}
		return reflect.DeepEqual(a, b)
	}
	for range 5000 {
		said, set := drawnSet(draw, now)
		first := Count(at(now), said, set)
		mixed := slices.Clone(set)
		draw.Shuffle(len(mixed), func(i, j int) { mixed[i], mixed[j] = mixed[j], mixed[i] })
		if c := Count(at(now), said, mixed); !same(first, c) {
			t.Fatalf("%+v and %+v are the answers of one state, %+v", first, c, set)
		}
		again := at(now + 3600)
		if !first.Again.IsZero() {
			again = first.Again
			if then := Count(again, said, set); same(first, then) {
				t.Fatalf("%+v is still the answer when it said that it changes; %+v, %+v", first, said, set)
			}
		}
		if before := Count(again.Add(-tick), said, set); !same(first, before) {
			t.Fatalf("%+v is %+v by %s, sooner than it said; %+v, %+v", first, before, again, said, set)
		}
	}
}

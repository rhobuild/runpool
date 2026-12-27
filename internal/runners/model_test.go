// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"
)

// What the model takes for true of GitHub: a set is given jobs while it has
// fewer than it announces, a job with no runner is taken back after five
// minutes and ended the third time, and a set at 0 hears nothing until its
// number is raised.
const (
	lapse   = 5 * time.Minute
	strikes = 3
	boot    = 8 * time.Second
)

type modelJob struct {
	queued, assigned, end time.Time
	lasts                 time.Duration
	strikes               int
}

// modelSet is one scale set, on both sides.
type modelSet struct {
	id   int64
	size Resources
	// closed has no session, and held may start nobody.
	closed, held bool
	// arrivals gives the next job, and nil when no more come by themselves.
	arrivals func() (after, lasts time.Duration)
	next     *modelJob

	queue, assigned []*modelJob
	announced       int
	said            Number
	rows            []Runner
	boots           map[int64]time.Time
	jobs            map[int64]*modelJob
	// over are the jobs that ended and that GitHub still counts, by their
	// runners, and finishes has when those runners are seen to finish. told says that a
	// message waits for the set, and named has the runners whose end it tells.
	over, finishes map[int64]time.Time
	told           bool
	named          []int64

	done, misses, lost, starts, empty int
	longest                           time.Duration
	// passed are the starts of each other set since a job of this one waits.
	passed map[int64]int
}

// model is a machine with its scale sets, led by Count and Seats alone.
type model struct {
	*testing.T
	now         time.Time
	whole       Resources
	sets        []*modelSet
	seats       Seats
	last        int64
	backInFront bool
	draw        *rand.Rand
	// behind is how long GitHub counts a job that has ended, seen how long its
	// runner goes on after it, and tells that a message names that runner.
	behind, seen time.Duration
	tells        bool
	// strict takes each step of the seats three times, to hold what is true of
	// all of them. It is slow.
	strict bool
	// used is the time of each processor at work, and overtaken the most that
	// one set was served while a job of another waited.
	used      float64
	overtaken int
}

// cores is a size by its processors, with memory that is never what lacks.
func cores(n int64) Resources { return Resources{NanoCPUs: n * 1e9, MemoryBytes: 1 << 30} }

// newModel makes a machine and one set for each size, numbered from 1.
func newModel(t *testing.T, whole int64, sizes ...int64) *model {
	m := &model{T: t, now: at(0), tells: true, behind: 2 * time.Second, whole: Resources{NanoCPUs: whole * 1e9, MemoryBytes: 1 << 50}, draw: rand.New(rand.NewPCG(1, 2))}
	for _, size := range sizes {
		m.add(size)
	}
	return m
}

func (m *model) add(size int64) *modelSet {
	s := &modelSet{id: int64(len(m.sets) + 1), size: cores(size),
		boots: map[int64]time.Time{}, jobs: map[int64]*modelJob{}, over: map[int64]time.Time{}, finishes: map[int64]time.Time{}, passed: map[int64]int{}}
	m.sets = append(m.sets, s)
	return s
}

func (m *model) set(id int64) *modelSet { return m.sets[id-1] }

// queue adds jobs at GitHub, now.
func (m *model) queue(id int64, n int, lasts time.Duration) {
	for range n {
		m.set(id).queue = append(m.set(id).queue, &modelJob{queued: m.now, lasts: lasts})
	}
}

// count is the number that GitHub has for the set.
func (s *modelSet) count() int { return len(s.assigned) + len(s.jobs) + len(s.over) }

func (s *modelSet) unserved() bool { return len(s.queue)+len(s.assigned) > 0 }

// github is what GitHub does by itself, and whether it did something.
func (m *model) github(s *modelSet) bool {
	acted := false
	for id, until := range s.over {
		if !until.After(m.now) {
			delete(s.over, id)
			acted = true
			if m.tells {
				s.told, s.named = true, append(s.named, id)
			}
		}
	}
	for s.next != nil && !s.next.queued.After(m.now) {
		s.queue = append(s.queue, s.next)
		s.arrive()
		acted = true
	}
	for len(s.assigned) > 0 && m.now.Sub(s.assigned[0].assigned) >= lapse {
		j := s.assigned[0]
		s.assigned = s.assigned[1:]
		j.strikes++
		s.misses++
		acted, s.told = true, true
		switch {
		case j.strikes >= strikes:
			s.lost++
		case m.backInFront:
			s.queue = slices.Insert(s.queue, 0, j)
		default:
			s.queue = append(s.queue, j)
		}
	}
	for len(s.queue) > 0 && s.count() < s.announced {
		j := s.queue[0]
		s.queue = s.queue[1:]
		j.assigned = m.now
		s.assigned = append(s.assigned, j)
		acted, s.told = true, true
	}
	if s.told && s.announced > 0 && !s.closed {
		s.said, s.told = Number{AssignedJobs: s.count(), CountedAt: m.now}, false
		for _, id := range s.named {
			if i := s.row(id); i >= 0 {
				s.rows[i].AbsentFromAssignedJobsSince = m.now
			}
		}
		s.named = nil
	}
	return acted
}

func (s *modelSet) row(id int64) int {
	return slices.IndexFunc(s.rows, func(r Runner) bool { return r.ID == id })
}

// arrive draws the next job, after the one that has just come.
func (s *modelSet) arrive() {
	after, lasts := s.arrivals()
	s.next = &modelJob{queued: s.next.queued.Add(after), lasts: lasts}
}

// work lets the runners of a set go on, and says whether one did something.
func (m *model) work(s *modelSet) bool {
	acted := false
	for i := range s.rows {
		r := &s.rows[i]
		j := s.jobs[r.ID]
		ready, booting := s.boots[r.ID]
		switch {
		case booting && !ready.After(m.now):
			delete(s.boots, r.ID)
			r.State, r.RegisteredAt = Registered, m.now
			acted = true
		case r.State == Registered && r.FirstBusyAt.IsZero() && len(s.assigned) > 0:
			j = s.assigned[0]
			s.assigned = s.assigned[1:]
			s.jobs[r.ID], r.FirstBusyAt, j.end = j, m.now, m.now.Add(j.lasts)
			s.longest = max(s.longest, m.now.Sub(j.queued))
			s.told = true
			acted = true
		case j != nil && !j.end.After(m.now):
			delete(s.jobs, r.ID)
			s.over[r.ID], s.finishes[r.ID] = m.now.Add(m.behind), m.now.Add(m.seen)
			s.done++
			acted = true
		case r.State == Registered && !s.finishes[r.ID].IsZero() && !s.finishes[r.ID].After(m.now):
			delete(s.finishes, r.ID)
			r.State, r.FinishedAt = Removed, m.now
			acted = true
		}
	}
	return acted
}

// lead is what the controller does: it counts each set, gives the machine out
// and does what it was told. It gives whether something changed, and when to
// look again.
func (m *model) lead() (acted bool, again time.Time) {
	m.Helper()
	var all []Runner
	var askers []Asker
	for _, s := range m.sets {
		c := Count(m.now, s.said, s.rows)
		if !c.Again.IsZero() {
			again = sooner(again, c.Again)
		}
		for _, id := range c.Excess {
			r := &s.rows[s.row(id)]
			if r.State == Registered && m.now.Sub(r.RegisteredAt) >= idleLimit {
				s.said = s.said.Shown(c.Busy, m.now)
			}
			r.State, r.FinishedAt, r.AbsentFromAssignedJobsSince = Removed, m.now, m.now
			delete(s.boots, id)
			s.empty++
			acted = true
		}
		s.rows = slices.DeleteFunc(s.rows, func(r Runner) bool {
			return r.State == Removed && (!r.AbsentFromAssignedJobsSince.IsZero() || r.FinishedAt.Before(c.UncountedBefore))
		})
		c = Count(m.now, s.said, s.rows)
		all = append(all, s.rows...)
		askers = append(askers, Asker{ScaleSetID: s.id, Size: s.size, Open: !s.closed, Held: s.held,
			Live: c.Live, Needed: c.Needed, Waiting: s.said.CountedAt, Due: c.Due})
	}
	free := Free(m.whole, Resources{}, all)
	t := m.ask(free, askers)
	if !t.Again.IsZero() {
		again = sooner(again, t.Again)
	}
	for _, id := range t.Start {
		s := m.set(id)
		m.last++
		s.rows = append(s.rows, Runner{ID: m.last, Size: s.size, Purpose: Job, State: Creating})
		s.boots[m.last] = m.now.Add(boot)
		free = free.less(s.size)
		s.starts++
		for _, other := range m.sets {
			if other != s && !other.closed && !other.held && other.unserved() {
				other.passed[id]++
				m.overtaken = max(m.overtaken, other.passed[id])
			}
		}
		clear(s.passed)
		acted = true
	}
	if free.NanoCPUs < 0 || free.MemoryBytes < 0 {
		m.Fatalf("at %s the runners take more than the machine has: %+v is free", m.now, free)
	}
	for _, s := range m.sets {
		if n, open := t.Announce[s.id]; open && n != s.announced {
			s.announced = n
			acted = true
		}
	}
	return acted, again
}

// ask takes one step of the seats. What is true of each: the answer is the same
// in whatever order the sets are given, and once it was followed there is
// nothing more to do.
func (m *model) ask(free Resources, askers []Asker) Turn {
	m.Helper()
	if !m.strict {
		return m.seats.Next(m.now, free, askers)
	}
	copied := Seats{order: slices.Clone(m.seats.order), asked: maps.Clone(m.seats.asked), kept: m.seats.kept}
	mixed := slices.Clone(askers)
	m.draw.Shuffle(len(mixed), func(i, j int) { mixed[i], mixed[j] = mixed[j], mixed[i] })
	t := m.seats.Next(m.now, free, askers)
	if other := copied.Next(m.now, free, mixed); !reflect.DeepEqual(t, other) {
		m.Fatalf("at %s the same state has two answers, %+v and %+v", m.now, t, other)
	}
	for i := range mixed {
		for _, id := range t.Start {
			if mixed[i].ScaleSetID == id {
				mixed[i].Live++
				mixed[i].Needed--
				free = free.less(mixed[i].Size)
			}
		}
	}
	if then := copied.Next(m.now, free, mixed); len(then.Start) > 0 || !maps.Equal(then.Announce, t.Announce) || !then.Again.Equal(t.Again) {
		m.Fatalf("at %s the answer %+v is another one once it was followed: %+v", m.now, t, then)
	}
	return t
}

// run goes from one moment to the next in which something happens. Nobody looks
// at a moment that no answer named.
func (m *model) run(until time.Duration) {
	m.Helper()
	end := at(0).Add(until)
	for m.now.Before(end) {
		next := end
		for acted := true; acted; {
			acted = false
			for _, s := range m.sets {
				for m.work(s) || m.github(s) {
					acted = true
				}
			}
			did, again := m.lead()
			acted = acted || did
			next = end
			if !again.IsZero() {
				next = sooner(next, again)
			}
		}
		busy := int64(0)
		for _, s := range m.sets {
			if !s.unserved() {
				clear(s.passed)
			}
			for _, ready := range s.boots {
				next = sooner(next, ready)
			}
			for _, j := range s.jobs {
				next = sooner(next, j.end)
			}
			if len(s.assigned) > 0 {
				next = sooner(next, s.assigned[0].assigned.Add(lapse))
			}
			for _, until := range s.over {
				next = sooner(next, until)
			}
			for _, until := range s.finishes {
				next = sooner(next, until)
			}
			if s.next != nil {
				next = sooner(next, s.next.queued)
			}
			for _, r := range s.rows {
				if r.State != Removed {
					busy += s.size.NanoCPUs
				}
			}
		}
		m.used += float64(busy) / float64(m.whole.NanoCPUs) * next.Sub(m.now).Seconds()
		m.now = next
	}
}

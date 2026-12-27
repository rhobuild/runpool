// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"cmp"
	"maps"
	"slices"
	"time"
)

const (
	// turn is how long a place is offered to a seat that does not take it.
	turn = 3 * time.Second
	// spent is how long a job is taken to be still here with no runner. GitHub
	// takes it back after some five minutes, and a set that announces 0 is not
	// told.
	spent = 4 * time.Minute
	// returned is when GitHub has taken back a job that no runner took, and given
	// it again to a set that announces more than it runs. It took 300.9 s for a
	// first time. The page of its client says that the later ones take longer.
	returned = 5*time.Minute + 5*time.Second
	// keeps is how long room is kept for a seat that does not fit while nothing
	// says that its set has a job. A longer one leaves the machine empty for
	// nobody, and a shorter one lets more jobs come before there is a place.
	keeps = 30 * time.Minute
	// atLeast is what a set announces while it is offered nothing. At 0 its jobs
	// stay at GitHub, which delivers them once the number is raised. If GitHub
	// ever stops doing so, 1 is the way out, and then GitHub ends some jobs of a
	// machine that stays full.
	atLeast = 0
	// quiet is the seat that all the sets with no work share. No row has it as
	// its id.
	quiet int64 = 0
)

// Asker is a scale set, as the seats see it. One whose size never fits is not
// given to them, since room would be kept for it without end. What cannot be
// removed from the machine counts there as a part of the reserve.
type Asker struct {
	ScaleSetID int64 // its row
	Size       Resources
	// Open says that it has a session, and Held that it may start nobody now.
	Open, Held   bool
	Live, Needed int
	// Waiting is when GitHub last said that the jobs of Needed are here, and Due
	// is when its count may show one more, as Tally says.
	Waiting, Due time.Time
}

// here reports whether a job waits here for a runner. A spent one may have gone
// back to GitHub, and starts nobody until GitHub says it again.
func (a *Asker) here(now time.Time) bool { return a.Needed > 0 && now.Sub(a.Waiting) < spent }

// Turn is what the sets do until the next one.
type Turn struct {
	// Announce is how many jobs each set may have, by its row. A set with no
	// session is not in it.
	Announce map[int64]int
	// Start has a set once for each runner that it starts now.
	Start []int64
	// Again is when time alone changes this answer, and zero if it never does.
	Again time.Time
}

// Seats hands out the room of the machine in turn. Each set with work has a
// seat, and all the quiet ones share one. The zero value is a machine that has
// just started: nothing of it is stored, since a turn is only seconds long.
type Seats struct {
	order []int64
	// asked has the seats that are offered a place, and since when.
	asked map[int64]time.Time
	kept  keeping
}

// keeping is the seat that room is kept for though nothing says that its set has
// a job, and since when. The quiet seat stands for none.
type keeping struct {
	seat  int64
	since time.Time
}

// Next gives what to announce and whom to start. It is one step: whoever calls
// it does what it says and calls again when something changes.
//
// A job that is here goes first, by the order of the seats, and room is kept for
// one that does not fit yet. With none here, each free place is offered to one
// seat, whose set announces one more than it runs. The others announce 0, also
// while their jobs run, or GitHub would give them the place of each that ends.
func (s *Seats) Next(now time.Time, free Resources, askers []Asker) Turn {
	t := Turn{Announce: map[int64]int{}}
	sets := map[int64]*Asker{}
	for _, a := range askers {
		if a.Open {
			t.Announce[a.ScaleSetID] = 0
		}
		if a.Open && !a.Held {
			t.Announce[a.ScaleSetID] = atLeast
			sets[a.ScaleSetID] = &a
		}
	}
	s.sit(now, sets)
	kept := s.kept
	s.kept = keeping{}
	free, waits := s.serve(now, free, sets, &t)
	if waits || !fits(sets, free) {
		s.asked = nil
		return t
	}
	s.pass(now, kept, sets)
	if len(s.order) == 1 {
		// Only the quiet ones are left, so the machine is open to all.
		s.asked = nil
		for set, a := range sets {
			t.Announce[set] = a.Live + max(1, a.Size.Fit(free))
		}
		return t
	}
	s.offer(now, free, kept, sets, &t)
	return t
}

// sit takes the seat of each set that is not served any more, and gives one to
// each that has a job here: at the place of the quiet seat while that one is
// asked, since the job is its answer, and else at the end.
func (s *Seats) sit(now time.Time, sets map[int64]*Asker) {
	s.order = slices.DeleteFunc(s.order, func(seat int64) bool { return seat != quiet && sets[seat] == nil })
	if !slices.Contains(s.order, quiet) {
		s.order = append(s.order, quiet)
	}
	for _, a := range slices.SortedFunc(maps.Values(sets), func(a, b *Asker) int {
		return cmp.Or(a.Waiting.Compare(b.Waiting), cmp.Compare(a.ScaleSetID, b.ScaleSetID))
	}) {
		if !a.here(now) || slices.Contains(s.order, a.ScaleSetID) {
			continue
		}
		at := len(s.order)
		if _, asked := s.asked[quiet]; asked {
			at = slices.Index(s.order, quiet)
		}
		s.order = slices.Insert(s.order, at, a.ScaleSetID)
	}
}

// serve starts the jobs that are here, one for each seat in turn, and gives what
// is still free. It stops at the first that does not fit, whose room is kept.
func (s *Seats) serve(now time.Time, free Resources, sets map[int64]*Asker, t *Turn) (left Resources, waits bool) {
	for {
		i := slices.IndexFunc(s.order, func(seat int64) bool { return seat != quiet && sets[seat].here(now) })
		if i < 0 {
			return free, false
		}
		a := sets[s.order[i]]
		if a.Size.Fit(free) == 0 {
			for _, a := range sets {
				if a.here(now) {
					t.Again = sooner(t.Again, a.Waiting.Add(spent))
				}
			}
			return free, true
		}
		free = free.less(a.Size)
		a.Live++
		a.Needed--
		t.Start = append(t.Start, a.ScaleSetID)
		s.order = append(slices.Delete(s.order, i, i+1), a.ScaleSetID)
		delete(s.asked, a.ScaleSetID)
	}
}

// pass ends the turns that are over: a set that said nothing is quiet, and the
// quiet seat goes to the end. So is one that had room kept for long enough. It is
// heard with the quiet ones, and if a job of it goes back, its seat has the room
// until it fits.
func (s *Seats) pass(now time.Time, kept keeping, sets map[int64]*Asker) {
	if a := sets[kept.seat]; a != nil && a.Needed == 0 && !now.Before(kept.since.Add(keeps)) {
		s.order = slices.DeleteFunc(s.order, func(x int64) bool { return x == a.ScaleSetID })
	}
	for _, seat := range slices.Clone(s.order) {
		if _, asked := s.asked[seat]; !asked || now.Before(s.until(seat, sets)) {
			continue
		}
		delete(s.asked, seat)
		s.order = slices.DeleteFunc(s.order, func(x int64) bool { return x == seat })
		if seat == quiet {
			s.order = append(s.order, quiet)
		}
	}
}

// until is when the turn of a seat that is asked ends. Its answer may be a job
// that the count hides until it is due, and the place waits for that one. GitHub
// says nothing of a spent job that the set still has, so that turn lasts until it
// took it back.
func (s *Seats) until(seat int64, sets map[int64]*Asker) time.Time {
	end := s.asked[seat].Add(turn)
	a := sets[seat]
	if a != nil && a.Due.After(end) {
		end = a.Due
	}
	if a != nil && a.Needed > 0 && a.Waiting.Add(returned).After(end) {
		end = a.Waiting.Add(returned)
	}
	return end
}

// offer gives each free place to one seat, in their order. The quiet sets are
// asked together, so that many of them cost one turn and not one each. Those of
// them that do not fit are asked too: with other work on the machine, a job that
// goes back once is how a large size is heard at all.
func (s *Seats) offer(now time.Time, free Resources, kept keeping, sets map[int64]*Asker, t *Turn) {
	asked := map[int64]time.Time{}
	for _, seat := range s.order {
		if !fits(sets, free) {
			break
		}
		var those []*Asker
		if seat != quiet {
			a := sets[seat]
			if a.Size.Fit(free) == 0 {
				// Room is kept until its turn can come. A job that came before its
				// place is free would go back, and GitHub is taken to end one that does
				// so three times.
				if a.Needed == 0 {
					if kept.seat != seat {
						kept = keeping{seat, now}
					}
					s.kept, t.Again = kept, kept.since.Add(keeps)
				}
				break
			}
			those = []*Asker{a}
		} else {
			for set, a := range sets {
				if !slices.Contains(s.order, set) {
					those = append(those, a)
				}
			}
		}
		if len(those) == 0 {
			continue
		}
		smallest := those[0].Size
		for _, a := range those {
			t.Announce[a.ScaleSetID] = a.Live + 1
			smallest = Resources{
				NanoCPUs: min(smallest.NanoCPUs, a.Size.NanoCPUs), MemoryBytes: min(smallest.MemoryBytes, a.Size.MemoryBytes),
				SwapBytes: min(smallest.SwapBytes, a.Size.SwapBytes),
			}
		}
		free = free.less(smallest)
		if asked[seat] = now; !s.asked[seat].IsZero() {
			asked[seat] = s.asked[seat]
		}
	}
	s.asked = asked
	for seat := range asked {
		t.Again = sooner(t.Again, s.until(seat, sets))
	}
}

// fits reports whether there is room for one runner more of any of the sets.
func fits(sets map[int64]*Asker, free Resources) bool {
	for _, a := range sets {
		if a.Size.Fit(free) > 0 {
			return true
		}
	}
	return false
}

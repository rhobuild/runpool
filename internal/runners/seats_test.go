// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"maps"
	"slices"
	"testing"
	"time"
)

// step asks the seats once and holds the whole of the answer. again is in
// seconds, and 0 is never.
func step(t *testing.T, s *Seats, now, free int, askers []Asker, announce map[int64]int, start []int64, again int) {
	t.Helper()
	room := Resources{NanoCPUs: int64(free) * 1e9, MemoryBytes: 1 << 50}
	got := s.Next(at(now), room, askers)
	if !maps.Equal(got.Announce, announce) {
		t.Errorf("at %d s with %d free the sets announce %v, and %v was expected", now, free, got.Announce, announce)
	}
	if !slices.Equal(got.Start, start) {
		t.Errorf("at %d s with %d free it starts %v, and %v was expected", now, free, got.Start, start)
	}
	when := time.Time{}
	if again > 0 {
		when = at(again)
	}
	if !got.Again.Equal(when) {
		t.Errorf("at %d s with %d free it looks again at %v, and %v was expected", now, free, got.Again, when)
	}
}

// idle is a set of one core with a session and nothing to do.
func idle(set int64) Asker { return Asker{ScaleSetID: set, Size: cores(1), Open: true} }

// busy is one that has so many runners.
func busy(set int64, live int) Asker {
	a := idle(set)
	a.Live = live
	return a
}

// waits is one whose jobs GitHub said at that second.
func waits(set int64, live, needed, said int) Asker {
	a := busy(set, live)
	a.Needed, a.Waiting = needed, at(said)
	return a
}

// Of two sets with a hundred jobs each and one place, each runs every other one.
func TestEndlessWorkKeepsNobodyWaiting(t *testing.T) {
	m := newModel(t, 1, 1, 1)
	m.queue(1, 100, 10*time.Minute)
	m.queue(2, 100, 10*time.Minute)
	m.run(5 * time.Hour)
	one, two := m.set(1).done, m.set(2).done
	if one+two < 28 || one-two > 1 || two-one > 1 {
		t.Errorf("one set ran %d jobs and the other %d in 5 hours, and some 14 each were expected", one, two)
	}
	if m.overtaken > 1 {
		t.Errorf("a set was served %d times while the other one waited", m.overtaken)
	}
}

// While its own job runs, a set that is not asked announces 0. With what it runs
// it would be given the place of that job when it ends, ahead of all the others.
func TestASetThatIsNotAskedAnnouncesNothing(t *testing.T) {
	var s Seats
	step(t, &s, 0, 1, []Asker{waits(1, 0, 1, 0), idle(2)}, map[int64]int{1: 0, 2: 0}, []int64{1}, 0)
	step(t, &s, 9, 0, []Asker{busy(1, 1), idle(2)}, map[int64]int{1: 0, 2: 0}, nil, 0)
	// Its job ended, and its seat is behind that of the quiet ones.
	step(t, &s, 99, 1, []Asker{idle(1), idle(2)}, map[int64]int{1: 0, 2: 1}, nil, 102)
}

// Forty quiet sets are asked together. The job of the last of them comes in the
// turn of another set, and is heard in the next turn, 3 s later.
func TestFortyQuietSetsCostOneTurn(t *testing.T) {
	const last = 41
	var s Seats
	all := []Asker{waits(1, 0, 1, 0)}
	zero, asked := map[int64]int{1: 0}, map[int64]int{1: 0}
	for set := int64(2); set <= last; set++ {
		all = append(all, idle(set))
		zero[set], asked[set] = 0, 1
	}
	step(t, &s, 0, 1, all, zero, []int64{1}, 0)
	// Its job ended, the quiet ones said nothing, and it is asked for 3 s.
	all[0] = idle(1)
	step(t, &s, 60, 1, all, asked, nil, 63)
	one := maps.Clone(zero)
	one[1] = 1
	step(t, &s, 63, 1, all, one, nil, 66)
	// It has nothing more, so the forty have the place again, and the last one
	// answers.
	open := maps.Clone(asked)
	open[1] = 1
	step(t, &s, 66, 1, all, open, nil, 0)
	all[last-1] = waits(last, 0, 1, 67)
	step(t, &s, 67, 1, all, zero, []int64{last}, 0)
}

// Three jobs that come together start in one step, on a machine that is open.
func TestThreeJobsOfOneRepositoryRunTogether(t *testing.T) {
	var s Seats
	step(t, &s, 0, 3, []Asker{idle(1), idle(2)}, map[int64]int{1: 3, 2: 3}, nil, 0)
	step(t, &s, 1, 3, []Asker{waits(1, 0, 3, 1), idle(2)}, map[int64]int{1: 0, 2: 0}, []int64{1, 1, 1}, 0)
}

// sized is a set of so many cores.
func sized(a Asker, n int64) Asker {
	a.Size = cores(n)
	return a
}

// A job of four cores is here, and three are free. Nobody is asked and no small
// job starts, though one is here too, until the large one has its room.
func TestALargeSizeRunsAmongSmallOnes(t *testing.T) {
	var s Seats
	large, small := sized(waits(1, 0, 1, 10), 4), waits(2, 1, 1, 11)
	zero := map[int64]int{1: 0, 2: 0}
	step(t, &s, 11, 3, []Asker{large, small}, zero, nil, 10+240)
	small.Live = 0
	step(t, &s, 20, 4, []Asker{large, small}, zero, []int64{1}, 11+240)

	// The same, for two days: the small jobs alone would fill the machine.
	m := newModel(t, 4, 4, 1)
	m.queue(1, 5, 10*time.Minute)
	m.queue(2, 2000, 7*time.Minute)
	m.run(6 * time.Hour)
	if done, lost := m.set(1).done, m.set(1).lost+m.set(2).lost; done != 5 || lost > 0 {
		t.Errorf("%d of the 5 large jobs ran in 6 hours, and GitHub ended %d jobs", done, lost)
	}
}

// A seat whose size does not fit keeps the room and is not asked. Its next job
// would come before there is a place for it, and go back. Nothing says that there
// is one, so half an hour later it is asked with the quiet ones and stops nobody.
func TestASeatThatDoesNotFitIsNotAsked(t *testing.T) {
	const until = 60 + 30*60
	large, small := func(live int) Asker { return sized(busy(1, live), 4) }, idle(2)
	var s Seats
	step(t, &s, 0, 4, []Asker{sized(waits(1, 0, 1, 0), 4), small}, map[int64]int{1: 0, 2: 0}, []int64{1}, 0)
	// Its job ended. The quiet one is asked first, and three cores are left.
	step(t, &s, 60, 4, []Asker{large(0), small}, map[int64]int{1: 0, 2: 1}, nil, 63)
	step(t, &s, 61, 4, []Asker{large(0), waits(2, 0, 1, 61)}, map[int64]int{1: 0, 2: 0}, []int64{2}, until)
	step(t, &s, 90, 3, []Asker{large(0), busy(2, 1)}, map[int64]int{1: 0, 2: 0}, nil, until)
	t.Run("the_small_job_ends", func(t *testing.T) {
		s := Seats{order: slices.Clone(s.order), asked: maps.Clone(s.asked), kept: s.kept}
		step(t, &s, 99, 4, []Asker{large(0), small}, map[int64]int{1: 1, 2: 0}, nil, 102)
		// Its job comes and ends, and it has room kept anew.
		step(t, &s, 100, 4, []Asker{sized(waits(1, 0, 1, 100), 4), small}, map[int64]int{1: 0, 2: 0}, []int64{1}, 0)
		step(t, &s, 5000, 4, []Asker{large(0), small}, map[int64]int{1: 0, 2: 1}, nil, 5003)
	})
	t.Run("a_job_of_it_is_known", func(t *testing.T) {
		s := Seats{order: slices.Clone(s.order), asked: maps.Clone(s.asked), kept: s.kept}
		step(t, &s, until, 3, []Asker{sized(waits(1, 0, 1, 100), 4), busy(2, 1)}, map[int64]int{1: 0, 2: 0}, nil, 0)
	})
	t.Run("it_goes_on", func(t *testing.T) {
		step(t, &s, until, 3, []Asker{large(0), busy(2, 1)}, map[int64]int{1: 1, 2: 0}, nil, until+3)
		step(t, &s, until+3, 3, []Asker{large(0), busy(2, 1)}, map[int64]int{1: 1, 2: 2}, nil, until+6)
	})
}

// The quiet ones are asked together, and take the least that one of them takes.
func TestTheQuietOnesLeaveRoomForOthers(t *testing.T) {
	quick, wide, third := idle(1), idle(2), busy(3, 1)
	quick.Size, wide.Size, third.Size = Resources{3e9, gib, 0}, Resources{1e9, 3 * gib, 0}, Resources{2e9, 2 * gib, 0}
	s := Seats{order: []int64{quiet, 3}}
	turn := s.Next(at(0), Resources{NanoCPUs: 4e9, MemoryBytes: 4 * gib}, []Asker{quick, wide, third})
	if want := map[int64]int{1: 1, 2: 1, 3: 2}; !maps.Equal(turn.Announce, want) {
		t.Errorf("the sets announce %v, and %v was expected", turn.Announce, want)
	}
}

// TestTheQuietOnesTakeTheLeastOfEachResource, of whichever of them it is: the next seat has what is
// left of it, and with one unit less it has no room. A map gives them in any order, and a wrong
// least may be right when one of them comes first, so each is asked many times.
func TestTheQuietOnesTakeTheLeastOfEachResource(t *testing.T) {
	quick, wide, third := idle(1), idle(2), busy(3, 1)
	quick.Size, wide.Size, third.Size = Resources{3e9, gib, 6 * gib}, Resources{1e9, 3 * gib, 5 * gib}, Resources{2e9, 2 * gib, gib}
	for free, want := range map[Resources]int{
		{3e9, 3 * gib, 6 * gib}:     2,
		{3e9 - 1, 3 * gib, 6 * gib}: 0,
		{3e9, 3*gib - 1, 6 * gib}:   0,
		{3e9, 3 * gib, 6*gib - 1}:   0,
	} {
		for range 50 {
			s := Seats{order: []int64{quiet, 3}}
			if turn := s.Next(at(0), free, []Asker{quick, wide, third}); turn.Announce[3] != want {
				t.Fatalf("with %+v free the third announces %d, and %d was expected", free, turn.Announce[3], want)
			}
		}
	}
}

// A set was asked, and a job came as its last one ended. The count says when it
// is known, and until then nobody else gets its place.
func TestATurnWaitsForTheCount(t *testing.T) {
	var s Seats
	zero, here := map[int64]int{1: 0, 2: 0}, idle(1)
	step(t, &s, 0, 1, []Asker{waits(1, 0, 1, 0), idle(2)}, zero, []int64{1}, 0)
	step(t, &s, 60, 1, []Asker{idle(1), idle(2)}, map[int64]int{1: 0, 2: 1}, nil, 63)
	step(t, &s, 63, 1, []Asker{idle(1), idle(2)}, map[int64]int{1: 1, 2: 0}, nil, 66)
	here.Due = at(110)
	step(t, &s, 64, 1, []Asker{here, idle(2)}, map[int64]int{1: 1, 2: 0}, nil, 110)
	step(t, &s, 66, 1, []Asker{here, idle(2)}, map[int64]int{1: 1, 2: 0}, nil, 110)
	step(t, &s, 110, 1, []Asker{waits(1, 0, 1, 64), idle(2)}, zero, []int64{1}, 0)
}

// A set that cannot start a runner has no seat, whatever GitHub gave it.
func TestASetWithNoSessionStopsNobody(t *testing.T) {
	shut := func(a Asker) Asker { a.Open = false; return a }
	held := func(a Asker) Asker { a.Held = true; return a }
	first, second := waits(1, 0, 1, 0), waits(2, 0, 1, 5)
	t.Run("from_the_first_step", func(t *testing.T) {
		var s Seats
		step(t, &s, 5, 1, []Asker{shut(first), second}, map[int64]int{2: 0}, []int64{2}, 0)
	})
	t.Run("held", func(t *testing.T) {
		var s Seats
		step(t, &s, 5, 1, []Asker{held(first), second}, map[int64]int{1: 0, 2: 0}, []int64{2}, 0)
	})
	t.Run("in_its_turn", func(t *testing.T) {
		var s Seats
		step(t, &s, 0, 1, []Asker{first, idle(2), idle(3)}, map[int64]int{1: 0, 2: 0, 3: 0}, []int64{1}, 0)
		step(t, &s, 60, 1, []Asker{idle(1), idle(2), idle(3)}, map[int64]int{1: 0, 2: 1, 3: 1}, nil, 63)
		step(t, &s, 63, 1, []Asker{idle(1), idle(2), idle(3)}, map[int64]int{1: 1, 2: 0, 3: 0}, nil, 66)
		step(t, &s, 64, 1, []Asker{shut(idle(1)), idle(2), idle(3)}, map[int64]int{2: 1, 3: 1}, nil, 0)
	})
	t.Run("while_room_is_kept_for_it", func(t *testing.T) {
		var s Seats
		step(t, &s, 5, 1, []Asker{sized(first, 2), second}, map[int64]int{1: 0, 2: 0}, nil, 240)
		step(t, &s, 6, 1, []Asker{sized(shut(first), 2), second}, map[int64]int{2: 0}, []int64{2}, 0)
	})
}

// A job waits at GitHub for a place. When one is free it starts within 5 s, and
// 3 more for each seat ahead of it that has nothing.
func TestAFreePlaceIsUsedWithinFiveSeconds(t *testing.T) {
	const comes, ends = 20 * time.Second, boot + 10*time.Minute
	for _, c := range []struct {
		name   string
		of     int64
		silent int
	}{
		{"at_once", 4, 0},
		{"three_more_for_each_silent_seat", 3, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newModel(t, 3, 1, 1, 1, 1)
			m.queue(1, 1, 10*time.Minute)
			m.queue(2, 1, 20*time.Minute)
			m.queue(3, 1, 30*time.Minute)
			m.run(comes)
			m.queue(c.of, 1, time.Minute)
			m.run(time.Hour)
			free := m.set(c.of).longest - (ends - comes) - boot
			if most := 5*time.Second + time.Duration(c.silent)*3*time.Second; m.set(c.of).longest == 0 || free > most {
				t.Errorf("the place was free for %s before the job had it, and at most %s was expected", free, most)
			}
		})
	}
}

// A job that waited here for four minutes has perhaps gone back, so no runner
// starts for it. Its set keeps its seat and the room, and is asked once it fits,
// until GitHub had the time to give the job again.
func TestAJobThatWaitedTooLongIsAskedForAgain(t *testing.T) {
	zero := map[int64]int{1: 0, 2: 0}
	old, other := sized(waits(1, 0, 1, 0), 2), busy(2, 1)
	kept := func(t *testing.T) *Seats {
		s := &Seats{}
		step(t, s, 0, 1, []Asker{old, other}, zero, nil, 240)
		// The quiet one is asked before it, and then nobody.
		step(t, s, 240, 1, []Asker{old, other}, map[int64]int{1: 0, 2: 2}, nil, 243)
		step(t, s, 243, 1, []Asker{old, other}, zero, nil, 0)
		step(t, s, 270, 2, []Asker{old, idle(2)}, map[int64]int{1: 1, 2: 0}, nil, 305)
		return s
	}
	t.Run("it_comes_again", func(t *testing.T) {
		step(t, kept(t), 301, 2, []Asker{sized(waits(1, 0, 1, 301), 2), idle(2)}, zero, []int64{1}, 0)
	})
	t.Run("it_does_not", func(t *testing.T) {
		step(t, kept(t), 305, 2, []Asker{old, idle(2)}, map[int64]int{1: 1, 2: 2}, nil, 0)
	})
}

// Two quiet sets have a job each, there is one place, and the jobs are long. The
// one that lost the turn goes back to GitHub once, and none is ended.
func TestTheJobThatLosesTheTurnGoesBackOnce(t *testing.T) {
	m := newModel(t, 1, 1, 1)
	m.queue(1, 1, 10*time.Minute)
	m.queue(2, 1, 10*time.Minute)
	m.run(time.Hour)
	for _, s := range m.sets {
		if s.done != 1 || s.lost > 0 {
			t.Errorf("set %d ran %d jobs, and GitHub ended %d", s.id, s.done, s.lost)
		}
	}
	if back := m.set(1).misses + m.set(2).misses; back != 1 {
		t.Errorf("a job went back %d times, and once was expected", back)
	}
}

// After a start nothing is known but what GitHub said, so the jobs that are here
// go by that, and two that came together by the id of their sets.
func TestTheFirstOrderIsThatOfTheJobs(t *testing.T) {
	var s Seats
	step(t, &s, 9, 2, []Asker{waits(1, 0, 1, 8), waits(2, 0, 1, 7), waits(3, 0, 1, 7)},
		map[int64]int{1: 0, 2: 0, 3: 0}, []int64{2, 3}, 8+240)
}

// A runner whose job GitHub completed has its place while it goes on. The next job of its set
// starts at once beside it, and waits when there is no other place.
func TestACompletedJobHoldsItsPlaceAlone(t *testing.T) {
	r := working(1, 0)
	r.AbsentFromAssignedJobsSince, r.Size = at(100), cores(1)
	c := Count(at(101), Number{AssignedJobs: 1, CountedAt: at(100)}, []Runner{r})
	next := waits(1, c.Live, c.Needed, 100)
	for places, want := range map[int64]struct {
		start []int64
		again int
	}{1: {nil, 100 + 240}, 2: {[]int64{1}, 0}} {
		var s Seats
		free := Free(Resources{NanoCPUs: places * 1e9, MemoryBytes: 1 << 50}, Resources{}, []Runner{r})
		step(t, &s, 101, int(free.NanoCPUs/1e9), []Asker{next}, map[int64]int{1: 0}, want.start, want.again)
	}
}

// Whom the seats cannot place starts nobody, and an empty machine has no answer
// to wait for.
func TestNobodyIsAskedWithNoRoom(t *testing.T) {
	var s Seats
	step(t, &s, 0, 0, []Asker{idle(1), busy(2, 1)}, map[int64]int{1: 0, 2: 0}, nil, 0)
	step(t, &s, 0, 9, nil, map[int64]int{}, nil, 0)
}

// With the quiet seat alone the machine is open. Each set may have as many jobs
// as fit beside those that it runs, and one that does not fit now is heard too.
func TestAnIdleMachineIsOpenToAll(t *testing.T) {
	var s Seats
	step(t, &s, 0, 3, []Asker{busy(1, 2), sized(idle(2), 4), sized(idle(3), 3)}, map[int64]int{1: 5, 2: 1, 3: 1}, nil, 0)
}

// A turn lasts from when the seat was asked, whatever happens meanwhile. A set
// that answers has a new one, and what a seat was asked before the machine was
// open is forgotten.
func TestATurnBeginsOnce(t *testing.T) {
	t.Run("a_set_that_answers", func(t *testing.T) {
		var s Seats
		step(t, &s, 0, 4, []Asker{waits(1, 0, 1, 0), idle(2)}, map[int64]int{1: 2, 2: 1}, []int64{1}, 3)
		step(t, &s, 1, 3, []Asker{busy(1, 1), idle(2)}, map[int64]int{1: 2, 2: 1}, nil, 3)
		step(t, &s, 2, 3, []Asker{waits(1, 1, 1, 2), idle(2)}, map[int64]int{1: 3, 2: 1}, []int64{1}, 3)
		// The quiet one said nothing and is asked anew. The other one has 2 s left.
		step(t, &s, 3, 2, []Asker{busy(1, 2), idle(2)}, map[int64]int{1: 3, 2: 1}, nil, 5)
	})
	t.Run("a_machine_that_was_full", func(t *testing.T) {
		var s Seats
		step(t, &s, 0, 2, []Asker{waits(1, 0, 1, 0), idle(2)}, map[int64]int{1: 0, 2: 1}, []int64{1}, 3)
		step(t, &s, 1, 0, []Asker{busy(1, 1), idle(2)}, map[int64]int{1: 0, 2: 0}, nil, 0)
		step(t, &s, 99, 1, []Asker{idle(1), idle(2)}, map[int64]int{1: 0, 2: 1}, nil, 102)
	})
	t.Run("a_machine_that_was_open", func(t *testing.T) {
		var s Seats
		shut := busy(1, 1)
		shut.Open = false
		step(t, &s, 0, 2, []Asker{waits(1, 0, 1, 0), idle(2)}, map[int64]int{1: 0, 2: 1}, []int64{1}, 3)
		step(t, &s, 1, 1, []Asker{shut, idle(2)}, map[int64]int{2: 1}, nil, 0)
		step(t, &s, 99, 2, []Asker{idle(1), waits(2, 0, 1, 99)}, map[int64]int{1: 1, 2: 0}, []int64{2}, 102)
	})
}

// Three jobs come at once for two places, and two of them are of quiet sets. They
// answer the seat that was asked first, so they go first.
func TestAnAnswerHasThePlaceOfItsTurn(t *testing.T) {
	var s Seats
	all := map[int64]int{1: 0, 2: 0, 3: 0}
	step(t, &s, 0, 1, []Asker{waits(1, 0, 1, 0), idle(2), idle(3)}, all, []int64{1}, 0)
	step(t, &s, 60, 2, []Asker{idle(1), idle(2), idle(3)}, map[int64]int{1: 1, 2: 1, 3: 1}, nil, 63)
	step(t, &s, 61, 2, []Asker{waits(1, 0, 1, 61), waits(2, 0, 1, 61), waits(3, 0, 1, 61)}, all, []int64{2, 3}, 61+240)
}

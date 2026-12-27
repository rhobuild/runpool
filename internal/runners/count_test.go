// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"slices"
	"testing"
	"time"
)

// at is a moment, by the seconds since these tests begin.
func at(seconds int) time.Time {
	return time.Date(2026, 1, 1, 0, 0, seconds, 0, time.UTC)
}

// The runners that the cases are made of.
func starting(id int64) Runner { return Runner{ID: id, Purpose: Job, State: Creating} }
func waiting(id int64, order int) Runner {
	return Runner{ID: id, Purpose: Job, State: Ordered, Ordered: at(order)}
}
func working(id int64, order int) Runner {
	r := waiting(id, order)
	r.Busy = at(order + 5)
	return r
}
func over(id int64, end int) Runner {
	r := working(id, end-100)
	r.State, r.Ended = Gone, at(end)
	return r
}

// TestAJobAssignedWhileOneSettlesIsServed: the number is said once, ten seconds
// after an end, and no other message has to come. The count says when to look
// again, and by then the runner that ended hides nobody.
func TestAJobAssignedWhileOneSettlesIsServed(t *testing.T) {
	said, set := Number{Assigned: 1, At: at(110)}, []Runner{over(1, 100)}
	first := Count(at(110), said, set)
	if first.Needed != 0 || first.Settling != 1 {
		t.Errorf("ten seconds after the end: %+v; want the runner still settling", first)
	}
	if want := at(160).Add(tick); !first.Again.Equal(want) {
		t.Fatalf("it looks again at %s; want %s", first.Again, want)
	}
	if then := Count(first.Again, said, set); then.Needed != 1 || then.Settling != 0 || !then.Again.IsZero() {
		t.Errorf("a minute after the end: %+v; want one runner needed", then)
	}
}

// TestAJobGivenBeforeTheEndIsSeenIsServed: GitHub knows that a job is over
// before its runner is seen to end, so the number of the next job is the older of
// the two, and no other message has to come.
func TestAJobGivenBeforeTheEndIsSeenIsServed(t *testing.T) {
	set := []Runner{over(1, 100)}
	for _, heard := range []int{86, 98, 100} {
		said := Number{Assigned: 1, At: at(heard)}
		first := Count(at(101), said, set)
		if want := at(160).Add(tick); first.Needed != 0 || !first.Again.Equal(want) {
			t.Fatalf("with a number of %d s: %+v; want nobody needed until %s", heard, first, want)
		}
		if then := Count(first.Again, said, set); then.Needed != 1 {
			t.Errorf("a minute after the end, with a number of %d s: %+v; want one needed", heard, then)
		}
	}
}

// TestAClockThatIsPutBackHidesNoJob: a computer may start with a wrong time and
// correct it once its runners were found to have ended.
func TestAClockThatIsPutBackHidesNoJob(t *testing.T) {
	c := Count(at(100), Number{Assigned: 1, At: at(100)}, []Runner{over(1, 7200)})
	if c.Needed != 1 || c.Settling != 0 {
		t.Errorf("%+v; want one needed and nobody settling", c)
	}
}

// TestTheCountSaysWhenAJobIsDue: who settles hides a job until enough of them
// have settled, and one that is hidden by an older end alone has no time.
func TestTheCountSaysWhenAJobIsDue(t *testing.T) {
	set := []Runner{over(1, 100), over(2, 90), over(3, 80), working(4, 0)}
	for assigned, want := range map[int]time.Time{
		1: {},
		2: at(160).Add(tick),
		3: at(150).Add(tick),
		4: at(140).Add(tick),
		5: at(140).Add(tick),
	} {
		if c := Count(at(105), Number{Assigned: assigned, At: at(104)}, set); !c.Due.Equal(want) {
			t.Errorf("with %d assigned: %+v; want one due at %s", assigned, c, want)
		}
		if c := Count(at(105), Number{Assigned: assigned, At: at(10)}, set); !c.Due.IsZero() {
			t.Errorf("with %d assigned and a number of before: %+v; want none due", assigned, c)
		}
	}
}

// TestAFinishedJobStartsNoCapsule: two jobs change runners, so one ends whose
// own job, by the order in which they came, still runs.
func TestAFinishedJobStartsNoCapsule(t *testing.T) {
	said := Number{Assigned: 2, At: at(0)}
	if c := Count(at(10), said, []Runner{working(1, 0), working(2, 0)}); c.Needed != 0 || c.Busy != 2 {
		t.Fatalf("with both at work: %+v; want nobody needed", c)
	}
	for _, state := range []State{Ended, Gone} {
		first := over(1, 100)
		first.State = state
		c := Count(at(101), said, []Runner{first, working(2, 0)})
		if c.Needed != 0 || c.Live != 1 || c.Settling != 1 || len(c.Back) > 0 {
			t.Errorf("one is %s: %+v; want nobody needed and nobody taken back", state, c)
		}
	}
}

// TestANumberOlderThanAnEndIsNotCountedAgain: an hour with no message leaves a
// number that has the finished job, and time does not correct it.
func TestANumberOlderThanAnEndIsNotCountedAgain(t *testing.T) {
	said, set := Number{Assigned: 1, At: at(0)}, []Runner{over(1, 100)}
	for _, now := range []int{101, 160, 161, 220, 3700} {
		c := Count(at(now), said, set)
		if c.Needed != 0 || c.Settling != 1 || !c.Again.IsZero() {
			t.Errorf("%d seconds after the end: %+v; want nobody needed", now-100, c)
		}
		if c.Settle.After(at(100)) {
			t.Errorf("%d seconds after the end the store is told to settle who ended before %s", now-100, c.Settle)
		}
	}
	// The next message has a job more, and the one that ended is out of it.
	if c := Count(at(3701), Number{Assigned: 1, At: at(3701)}, set); c.Needed != 1 {
		t.Errorf("after the next message: %+v; want one needed", c)
	}
}

// TestARunnerThatHadNoJobSettlesAtOnce, or taking one back would hide the next
// job for a minute.
func TestARunnerThatHadNoJobSettlesAtOnce(t *testing.T) {
	back := Runner{ID: 1, Purpose: Job, State: Gone, Ended: at(100), Settled: at(100)}
	if c := Count(at(101), Number{Assigned: 1, At: at(101)}, []Runner{back}); c.Needed != 1 || c.Settling != 0 {
		t.Errorf("%+v; want a runner for the job that has just come", c)
	}
}

// TestAClosedJobHidesNoWaitingOne: its runner goes on, and takes no job any more. It is
// not taken back either, also when it never said that it had one.
func TestAClosedJobHidesNoWaitingOne(t *testing.T) {
	for name, r := range map[string]Runner{"it said that it has a job": working(1, 0), "it never said so": waiting(1, 0)} {
		r.Settled = at(200)
		for assigned := range 2 {
			c := Count(at(201), Number{Assigned: assigned, At: at(200)}, []Runner{r})
			if c.Needed != assigned || c.Live+c.Busy+c.Settling+len(c.Back) != 0 || !c.Again.IsZero() {
				t.Errorf("%s, with %d assigned: %+v; want as many needed and nothing of the runner", name, assigned, c)
			}
		}
	}
}

// TestAProofIsNoRunnerOfTheCount: it gets no job, whatever its state.
func TestAProofIsNoRunnerOfTheCount(t *testing.T) {
	for _, state := range []State{Creating, Ready, Ended, Gone} {
		proof := Runner{ID: 1, Purpose: Proof, State: state, Ended: at(100)}
		if c := Count(at(101), Number{Assigned: 1, At: at(100)}, []Runner{proof}); c.Needed != 1 || c.Live+c.Settling+len(c.Back) != 0 {
			t.Errorf("a proof that is %s: %+v; want one runner needed and nothing of the proof", state, c)
		}
	}
}

// TestAnOpeningThatSaysNoneChangesNothing: any other number is new, also a lower
// one, or the job that it says would wait for a message.
func TestAnOpeningThatSaysNoneChangesNothing(t *testing.T) {
	had := Number{Assigned: 2, At: at(0)}
	for says, want := range map[int]Number{
		0: had,
		1: {Assigned: 1, At: at(50)},
		2: {Assigned: 2, At: at(50)},
		3: {Assigned: 3, At: at(50)},
	} {
		if got := had.Opened(says, at(50)); got != want {
			t.Errorf("an opening that says %d gives %+v; want %+v", says, got, want)
		}
	}
}

// TestACancelledJobStrandsNoOther: one runner is too many, and what goes is the
// one that has the least to lose. A runner that settles takes nobody else away:
// the job that keeps the number up may wait for one of those that stay.
func TestACancelledJobStrandsNoOther(t *testing.T) {
	ready := starting(4)
	ready.State = Ready
	for name, tc := range map[string]struct {
		assigned int
		set      []Runner
		want     []int64
	}{
		"no order goes first":       {2, []Runner{waiting(5, 90), starting(3), waiting(2, 80)}, []int64{3}},
		"the newest with no order":  {2, []Runner{starting(3), ready, waiting(5, 90)}, []int64{4}},
		"then the newest idle one":  {1, []Runner{waiting(2, 80), starting(3), waiting(5, 90)}, []int64{3, 5}},
		"one with a job stays":      {0, []Runner{working(1, 0), waiting(2, 80), working(3, 0)}, []int64{2}},
		"one that settles is apart": {1, []Runner{over(1, 95), waiting(2, 80), waiting(3, 90)}, []int64{3}},
		"none is too many":          {2, []Runner{working(1, 0), starting(2)}, nil},
		"one with no order waits":   {1, []Runner{ready}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			c := Count(at(100), Number{Assigned: tc.assigned, At: at(100)}, tc.set)
			if !slices.Equal(c.Back, tc.want) || c.Needed != 0 {
				t.Errorf("%+v; want %v taken back and nobody needed", c, tc.want)
			}
		})
	}
}

// TestAnIdleRunnerIsTakenBackAtItsLimit, whatever the number says, and it is one
// of those that are too many.
func TestAnIdleRunnerIsTakenBackAtItsLimit(t *testing.T) {
	set := []Runner{waiting(1, 0), waiting(2, 60)}
	said := Number{Assigned: 2, At: at(0)}
	before := Count(at(119), said, set)
	if len(before.Back) > 0 || !before.Again.Equal(at(120)) {
		t.Fatalf("a second before: %+v; want nobody taken back until 120", before)
	}
	for _, assigned := range []int{1, 2, 3} {
		c := Count(before.Again, Number{Assigned: assigned, At: at(0)}, set)
		if !slices.Equal(c.Back, []int64{1}) || !c.Again.Equal(at(180)) {
			t.Errorf("at its limit, with %d assigned: %+v; want 1 taken back, and 2 looked at when its own comes", assigned, c)
		}
	}
}

// TestAJobThatHasJustComeIsNotProvedAway: a runner that waited for two minutes
// says nothing of a job that was assigned a moment ago.
func TestAJobThatHasJustComeIsNotProvedAway(t *testing.T) {
	for _, tc := range []struct {
		said Number
		busy int
		want Number
	}{
		{Number{Assigned: 3, At: at(0)}, 1, Number{Assigned: 1, At: at(120)}},
		{Number{Assigned: 3, At: at(60)}, 1, Number{Assigned: 1, At: at(120)}},
		{Number{Assigned: 3, At: at(61)}, 1, Number{Assigned: 3, At: at(61)}},
		{Number{Assigned: 1, At: at(0)}, 1, Number{Assigned: 1, At: at(0)}},
		{Number{Assigned: 1, At: at(0)}, 2, Number{Assigned: 1, At: at(0)}},
	} {
		if got := tc.said.Proved(tc.busy, at(120)); got != tc.want {
			t.Errorf("%+v, with %d at work: %+v; want %+v", tc.said, tc.busy, got, tc.want)
		}
	}
}

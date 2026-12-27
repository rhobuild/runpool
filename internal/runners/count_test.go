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
func waiting(id int64, registered int) Runner {
	return Runner{ID: id, Purpose: Job, State: Registered, RegisteredAt: at(registered)}
}
func working(id int64, registered int) Runner {
	r := waiting(id, registered)
	r.FirstBusyAt = at(registered + 5)
	return r
}
func over(id int64, end int) Runner {
	r := working(id, end-100)
	r.State, r.FinishedAt = Removed, at(end)
	return r
}

// TestAJobAssignedWhileOneIsStillCountedIsServed: the number is said once, ten seconds
// after an end, and no other message has to come. The count says when to look
// again, and by then the runner that finished hides nobody.
func TestAJobAssignedWhileOneIsStillCountedIsServed(t *testing.T) {
	said, set := Number{AssignedJobs: 1, CountedAt: at(110)}, []Runner{over(1, 100)}
	first := Count(at(110), said, set)
	if first.Needed != 0 || first.StillCounted != 1 {
		t.Errorf("ten seconds after the end: %+v; want the runner still counted", first)
	}
	if want := at(160).Add(tick); !first.Again.Equal(want) {
		t.Fatalf("it looks again at %s; want %s", first.Again, want)
	}
	if then := Count(first.Again, said, set); then.Needed != 1 || then.StillCounted != 0 || !then.Again.IsZero() {
		t.Errorf("a minute after the end: %+v; want one runner needed", then)
	}
}

// TestAJobGivenBeforeTheEndIsSeenIsServed: GitHub knows that a job is over
// before its runner is seen to finish, so the number of the next job is the older of
// the two, and no other message has to come.
func TestAJobGivenBeforeTheEndIsSeenIsServed(t *testing.T) {
	set := []Runner{over(1, 100)}
	for _, heard := range []int{86, 98, 100} {
		said := Number{AssignedJobs: 1, CountedAt: at(heard)}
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
// correct it once its runners were found to have finished.
func TestAClockThatIsPutBackHidesNoJob(t *testing.T) {
	c := Count(at(100), Number{AssignedJobs: 1, CountedAt: at(100)}, []Runner{over(1, 7200)})
	if c.Needed != 1 || c.StillCounted != 0 {
		t.Errorf("%+v; want one needed and nobody still counted", c)
	}
}

// TestTheCountSaysWhenAJobIsDue: who is still counted hides a job until enough of
// them are not, and one that is hidden by an older end alone has no time.
func TestTheCountSaysWhenAJobIsDue(t *testing.T) {
	set := []Runner{over(1, 100), over(2, 90), over(3, 80), working(4, 0)}
	for assigned, want := range map[int]time.Time{
		1: {},
		2: at(160).Add(tick),
		3: at(150).Add(tick),
		4: at(140).Add(tick),
		5: at(140).Add(tick),
	} {
		if c := Count(at(105), Number{AssignedJobs: assigned, CountedAt: at(104)}, set); !c.Due.Equal(want) {
			t.Errorf("with %d assigned: %+v; want one due at %s", assigned, c, want)
		}
		if c := Count(at(105), Number{AssignedJobs: assigned, CountedAt: at(10)}, set); !c.Due.IsZero() {
			t.Errorf("with %d assigned and a number of before: %+v; want none due", assigned, c)
		}
	}
}

// TestAFinishedJobStartsNoCapsule: two jobs change runners, so one finishes whose
// own job, by the order in which they came, still runs.
func TestAFinishedJobStartsNoCapsule(t *testing.T) {
	said := Number{AssignedJobs: 2, CountedAt: at(0)}
	if c := Count(at(10), said, []Runner{working(1, 0), working(2, 0)}); c.Needed != 0 || c.Busy != 2 {
		t.Fatalf("with both at work: %+v; want nobody needed", c)
	}
	for _, state := range []State{Finished, Removed} {
		first := over(1, 100)
		first.State = state
		c := Count(at(101), said, []Runner{first, working(2, 0)})
		if c.Needed != 0 || c.Live != 1 || c.StillCounted != 1 || len(c.Excess) > 0 {
			t.Errorf("one is %s: %+v; want nobody needed and nobody scaled down", state, c)
		}
	}
}

// TestANumberOlderThanAnEndIsNotCountedAgain: an hour with no message leaves a
// number that has the finished job, and time does not correct it.
func TestANumberOlderThanAnEndIsNotCountedAgain(t *testing.T) {
	said, set := Number{AssignedJobs: 1, CountedAt: at(0)}, []Runner{over(1, 100)}
	for _, now := range []int{101, 160, 161, 220, 3700} {
		c := Count(at(now), said, set)
		if c.Needed != 0 || c.StillCounted != 1 || !c.Again.IsZero() {
			t.Errorf("%d seconds after the end: %+v; want nobody needed", now-100, c)
		}
		if c.UncountedBefore.After(at(100)) {
			t.Errorf("%d seconds after the end the store is told that who finished before %s counts no more", now-100, c.UncountedBefore)
		}
	}
	// The next message has a job more, and the one that finished is out of it.
	if c := Count(at(3701), Number{AssignedJobs: 1, CountedAt: at(3701)}, set); c.Needed != 1 {
		t.Errorf("after the next message: %+v; want one needed", c)
	}
}

// TestARunnerThatHadNoJobIsNotCounted, or scaling one down would hide the next
// job for a minute.
func TestARunnerThatHadNoJobIsNotCounted(t *testing.T) {
	idle := Runner{ID: 1, Purpose: Job, State: Removed, FinishedAt: at(100), AbsentFromAssignedJobsSince: at(100)}
	if c := Count(at(101), Number{AssignedJobs: 1, CountedAt: at(101)}, []Runner{idle}); c.Needed != 1 || c.StillCounted != 0 {
		t.Errorf("%+v; want a runner for the job that has just come", c)
	}
}

// TestACompletedJobHidesNoWaitingOne: its runner goes on, and takes no job any more. It
// is not scaled down either, also when it never said that it had one.
func TestACompletedJobHidesNoWaitingOne(t *testing.T) {
	for name, r := range map[string]Runner{"it said that it has a job": working(1, 0), "it never said so": waiting(1, 0)} {
		r.AbsentFromAssignedJobsSince = at(200)
		for assigned := range 2 {
			c := Count(at(201), Number{AssignedJobs: assigned, CountedAt: at(200)}, []Runner{r})
			if c.Needed != assigned || c.Live+c.Busy+c.StillCounted+len(c.Excess) != 0 || !c.Again.IsZero() {
				t.Errorf("%s, with %d assigned: %+v; want as many needed and nothing of the runner", name, assigned, c)
			}
		}
	}
}

// TestAProbeIsNoRunnerOfTheCount: it gets no job, whatever its state.
func TestAProbeIsNoRunnerOfTheCount(t *testing.T) {
	for _, state := range []State{Creating, Provisioned, Finished, Removed} {
		probe := Runner{ID: 1, Purpose: Probe, State: state, FinishedAt: at(100)}
		if c := Count(at(101), Number{AssignedJobs: 1, CountedAt: at(100)}, []Runner{probe}); c.Needed != 1 || c.Live+c.StillCounted+len(c.Excess) != 0 {
			t.Errorf("a probe that is %s: %+v; want one runner needed and nothing of the probe", state, c)
		}
	}
}

// TestAnOpeningThatSaysNoneChangesNothing: any other number is new, also a lower
// one, or the job that it says would wait for a message.
func TestAnOpeningThatSaysNoneChangesNothing(t *testing.T) {
	had := Number{AssignedJobs: 2, CountedAt: at(0)}
	for says, want := range map[int]Number{
		0: had,
		1: {AssignedJobs: 1, CountedAt: at(50)},
		2: {AssignedJobs: 2, CountedAt: at(50)},
		3: {AssignedJobs: 3, CountedAt: at(50)},
	} {
		if got := had.Opened(says, at(50)); got != want {
			t.Errorf("an opening that says %d gives %+v; want %+v", says, got, want)
		}
	}
}

// TestACancelledJobStrandsNoOther: one runner is too many, and what goes is the
// one that has the least to lose. A runner that is still counted takes nobody else away:
// the job that keeps the number up may wait for one of those that stay.
func TestACancelledJobStrandsNoOther(t *testing.T) {
	provisioned := starting(4)
	provisioned.State = Provisioned
	for name, tc := range map[string]struct {
		assigned int
		set      []Runner
		want     []int64
	}{
		"not registered goes first":         {2, []Runner{waiting(5, 90), starting(3), waiting(2, 80)}, []int64{3}},
		"the newest that is not registered": {2, []Runner{starting(3), provisioned, waiting(5, 90)}, []int64{4}},
		"then the newest idle one":          {1, []Runner{waiting(2, 80), starting(3), waiting(5, 90)}, []int64{3, 5}},
		"one with a job stays":              {0, []Runner{working(1, 0), waiting(2, 80), working(3, 0)}, []int64{2}},
		"one still counted is apart":        {1, []Runner{over(1, 95), waiting(2, 80), waiting(3, 90)}, []int64{3}},
		"none is too many":                  {2, []Runner{working(1, 0), starting(2)}, nil},
		"one not registered waits":          {1, []Runner{provisioned}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			c := Count(at(100), Number{AssignedJobs: tc.assigned, CountedAt: at(100)}, tc.set)
			if !slices.Equal(c.Excess, tc.want) || c.Needed != 0 {
				t.Errorf("%+v; want %v scaled down and nobody needed", c, tc.want)
			}
		})
	}
}

// TestAnIdleRunnerIsScaledDownAtItsLimit, whatever the number says, and it is one
// of those that are too many.
func TestAnIdleRunnerIsScaledDownAtItsLimit(t *testing.T) {
	set := []Runner{waiting(1, 0), waiting(2, 60)}
	said := Number{AssignedJobs: 2, CountedAt: at(0)}
	before := Count(at(119), said, set)
	if len(before.Excess) > 0 || !before.Again.Equal(at(120)) {
		t.Fatalf("a second before: %+v; want nobody scaled down until 120", before)
	}
	for _, assigned := range []int{1, 2, 3} {
		c := Count(before.Again, Number{AssignedJobs: assigned, CountedAt: at(0)}, set)
		if !slices.Equal(c.Excess, []int64{1}) || !c.Again.Equal(at(180)) {
			t.Errorf("at its limit, with %d assigned: %+v; want 1 scaled down, and 2 looked at when its own comes", assigned, c)
		}
	}
}

// TestAJobThatHasJustComeStaysInTheNumber: a runner that waited for two minutes
// says nothing of a job that was assigned a moment ago.
func TestAJobThatHasJustComeStaysInTheNumber(t *testing.T) {
	for _, tc := range []struct {
		said Number
		busy int
		want Number
	}{
		{Number{AssignedJobs: 3, CountedAt: at(0)}, 1, Number{AssignedJobs: 1, CountedAt: at(120)}},
		{Number{AssignedJobs: 3, CountedAt: at(60)}, 1, Number{AssignedJobs: 1, CountedAt: at(120)}},
		{Number{AssignedJobs: 3, CountedAt: at(61)}, 1, Number{AssignedJobs: 3, CountedAt: at(61)}},
		{Number{AssignedJobs: 1, CountedAt: at(0)}, 1, Number{AssignedJobs: 1, CountedAt: at(0)}},
		{Number{AssignedJobs: 1, CountedAt: at(0)}, 2, Number{AssignedJobs: 1, CountedAt: at(0)}},
	} {
		if got := tc.said.Shown(tc.busy, at(120)); got != tc.want {
			t.Errorf("%+v, with %d at work: %+v; want %+v", tc.said, tc.busy, got, tc.want)
		}
	}
}

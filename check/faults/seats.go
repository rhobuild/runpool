// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	seated = "internal/runners/seats.go"
	roomed = "internal/runners/room.go"
)

func init() { List = append(List, seats...) }

// seats is what would leave a scale set without its turn, a place without a
// job, or a job with no place, and what would hide that a size never fits.
var seats = []Fault{
	{
		Name: "a set that is not asked takes the place of each job of its own that ends",
		File: seated,
		Old:  "			t.Announce[a.Set] = atLeast\n",
		New:  "			t.Announce[a.Set] = a.Live\n",
		Test: "TestASetThatIsNotAskedAnnouncesNothing",
	},
	{
		Name: "a set that may start nobody is given jobs",
		File: seated,
		Old:  "			t.Announce[a.Set] = 0\n",
		New:  "			t.Announce[a.Set] = 1\n",
		Test: "TestASetWithNoSessionStopsNobody/held",
	},
	{
		Name: "every set is always asked for a job more",
		File: seated,
		Old:  "			t.Announce[a.Set] = atLeast\n",
		New:  "			t.Announce[a.Set] = 1\n",
		Test: "TestTheModel/the_whole_machine",
	},
	{
		Name: "a set with no session keeps the machine for a job that it cannot start",
		File: seated,
		Old:  "		if a.Open && !a.Held {\n",
		New:  "		if !a.Held {\n",
		Test: "TestASetWithNoSessionStopsNobody/from_the_first_step",
	},
	{
		Name: "a set that is held starts a runner",
		File: seated,
		Old:  "		if a.Open && !a.Held {\n",
		New:  "		if a.Open {\n",
		Test: "TestASetWithNoSessionStopsNobody/held",
	},
	{
		Name: "a session that closes in its turn brings the controller down",
		File: seated,
		Old:  "seat != quiet && sets[seat] == nil",
		New:  "false",
		Test: "TestASetWithNoSessionStopsNobody/in_its_turn",
	},
	{
		Name: "an idle machine offers one place to a repository that has three jobs",
		File: seated,
		Old:  "a.Live + max(1, a.Size.Fit(free))",
		New:  "a.Live + 1",
		Test: "TestThreeJobsOfOneRepositoryRunTogether",
	},
	{
		Name: "small jobs go ahead of a large one that waits for its room",
		File: seated,
		Old:  "seat != quiet && sets[seat].here(now) })",
		New:  "seat != quiet && sets[seat].here(now) && sets[seat].Size.Fit(free) > 0 })",
		Test: "TestALargeSizeRunsAmongSmallOnes",
	},
	{
		Name: "a set that was served stays ahead of the others",
		File: seated,
		Old:  "		s.order = append(slices.Delete(s.order, i, i+1), a.Set)\n",
		Test: "TestEndlessWorkKeepsNobodyWaiting",
	},
	{
		Name: "a runner starts for a job that GitHub has perhaps taken back",
		File: seated,
		Old:  "a.Needed > 0 && now.Sub(a.Waiting) < spent",
		New:  "a.Needed > 0",
		Test: "TestAJobThatWaitedTooLongIsAskedForAgain",
	},
	{
		Name: "a turn lasts as long as a poll of GitHub",
		File: seated,
		Old:  "s.asked[seat].Add(turn)",
		New:  "s.asked[seat].Add(50 * time.Second)",
		Test: "TestAFreePlaceIsUsedWithinFiveSeconds/three_more_for_each_silent_seat",
	},
	{
		Name: "a job that goes back loses its seat before GitHub gives it again",
		File: seated,
		Old: `	if a != nil && a.Needed > 0 && a.Waiting.Add(returned).After(end) {
		end = a.Waiting.Add(returned)
	}
`,
		Test: "TestAJobThatWaitedTooLongIsAskedForAgain",
	},
	{
		Name: "each quiet set has a turn of its own",
		File: seated,
		Old:  "				if !slices.Contains(s.order, set) {\n",
		New:  "				if !slices.Contains(s.order, set) && len(those) == 0 {\n",
		Test: "TestFortyQuietSetsCostOneTurn",
	},
	{
		Name: "a set is given a job while there is no place of its size",
		File: seated,
		Old:  "			if a.Size.Fit(free) == 0 {\n				// Room",
		New:  "			if false {\n				// Room",
		Test: "TestASeatThatDoesNotFitIsNotAsked",
	},
	{
		Name: "a set with nothing to do keeps the machine until the longest job ends",
		File: seated,
		Old:  "a.Needed == 0 && !now.Before(kept.since.Add(keeps))",
		New:  "false",
		Test: "TestASeatThatDoesNotFitIsNotAsked/it_goes_on",
	},
	{
		Name: "a job that waited too long loses the room that is kept for it",
		File: seated,
		Old:  "a.Needed == 0 && !now.Before(kept.since.Add(keeps))",
		New:  "!now.Before(kept.since.Add(keeps))",
		Test: "TestASeatThatDoesNotFitIsNotAsked/a_job_of_it_is_known",
	},
	{
		Name: "a set loses its seat since room was kept for it long ago",
		File: seated,
		Old:  "	s.kept = keeping{}\n",
		Test: "TestASeatThatDoesNotFitIsNotAsked/the_small_job_ends",
	},
	{
		Name: "a turn is over before its set was asked, since the machine was full meanwhile",
		File: seated,
		Old:  "		s.asked = nil\n		return t\n",
		New:  "		return t\n",
		Test: "TestATurnBeginsOnce/a_machine_that_was_full",
	},
	{
		Name: "one large set with no work keeps the free places from the others",
		File: seated,
		Old:  "min(smallest.CPU, a.Size.CPU)",
		New:  "max(smallest.CPU, a.Size.CPU)",
		Test: "TestTheQuietOnesLeaveRoomForOthers",
	},
	{
		Name: "a place is given to another set while its own job is not counted yet",
		File: seated,
		Old:  "a != nil && a.Due.After(end)",
		New:  "false",
		Test: "TestATurnWaitsForTheCount",
	},
	{
		Name: "one free place is offered to every seat",
		File: seated,
		Old:  "		free = free.less(smallest)\n",
		Test: "TestFortyQuietSetsCostOneTurn",
	},
	{
		Name: "what the machine keeps for itself is given to jobs",
		File: roomed,
		Old:  "free := whole.less(reserve)",
		New:  "free := whole",
		Test: "TestWhatIsNotGoneHoldsItsPlace",
	},
	{
		Name: "a runner that ended gives its place while its containers are there",
		File: roomed,
		Old:  "r.State != Gone",
		New:  "r.State != Gone && r.State != Ended",
		Test: "TestWhatIsNotGoneHoldsItsPlace",
	},
	{
		Name: "a runner starts with less memory than its size",
		File: roomed,
		Old:  "part.free/part.takes",
		New:  "(part.free+1)/part.takes",
		Test: "TestHowManyFit/a_byte_is_missing",
	},
	{
		Name: "a size is refused for its processors when only its memory is too large",
		File: roomed,
		Old:  "size.CPU > room.CPU",
		New:  "size.CPU >= room.CPU",
		Test: "TestWhatNeverFitsIsNamed/larger_by_a_byte",
	},
	{
		Name: "swap that cannot be read is said to be none",
		File: roomed,
		Old:  "	case swap != nil && size.Swap > 0:\n",
		New:  "	case false:\n",
		Test: "TestWhatNeverFitsIsNamed/swap_not_read",
	},
	{
		Name: "a reserve of swap that cannot be read is not told",
		File: roomed,
		Old:  "	case swap != nil && reserve.Swap > 0:\n",
		New:  "	case false:\n",
		Test: "TestWhatNeverFitsIsNamed/swap_of_the_reserve",
	},
	{
		Name: "a machine that does not say its swap is taken for one with none",
		File: roomed,
		Old:  `	return 0, fmt.Errorf("%s does not say how much swap there is", name)`,
		New:  "	return 0, nil",
		Test: "TestTheSwapOfTheMachineIsRead/no_line",
	},
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const counted = "internal/runners/count.go"

func init() { List = append(List, count...) }

// count is what would start a runner for a job that is over, start none for one
// that waits, or take back the runner that a job is about to get.
var count = []Fault{
	{
		Name: "a job that comes just after another one ended waits for a message that does not come",
		File: counted,
		Old:  "r.Ended.Before(heard)",
		New:  "false",
		Test: "TestAJobAssignedWhileOneSettlesIsServed",
	},
	{
		Name: "a runner starts for a job that has just ended",
		File: counted,
		Old:  "			t.Settling++\n",
		Test: "TestAFinishedJobStartsNoCapsule",
	},
	{
		Name: "a set that hears nothing starts a runner for a job that ended a minute ago",
		File: counted,
		Old: `	if heard.Before(t.Settle) {
		t.Settle = heard
	}
`,
		Test: "TestANumberOlderThanAnEndIsNotCountedAgain",
	},
	{
		Name: "a message that comes just after a job ended starts a runner for that job",
		File: counted,
		Old:  "Settle: now.Add(-settles)",
		New:  "Settle: now",
		Test: "TestAJobAssignedWhileOneSettlesIsServed",
	},
	{
		Name: "a runner that was taken back hides the next job for a minute",
		File: counted,
		Old:  "!r.Settled.IsZero() || ",
		Test: "TestARunnerThatHadNoJobSettlesAtOnce",
	},
	{
		Name: "a clock that is put back an hour hides a job for that hour",
		File: counted,
		Old:  " || r.Ended.After(now.Add(settles))",
		Test: "TestAClockThatIsPutBackHidesNoJob",
	},
	{
		Name: "a start that only tries hides a job",
		File: counted,
		Old: `		if r.Purpose != Job {
			continue
		}
`,
		Test: "TestAProofIsNoRunnerOfTheCount",
	},
	{
		Name: "a session that opens forgets the jobs that a set has",
		File: counted,
		Old: `	if assigned == 0 && n.Assigned > 0 {
		return n
	}
`,
		Test: "TestAnOpeningThatSaysNoneChangesNothing",
	},
	{
		Name: "a job that waits as a session opens is taken for one of the last session",
		File: counted,
		Old:  "assigned == 0 && n.Assigned > 0",
		New:  "assigned < n.Assigned",
		Test: "TestAnOpeningThatSaysNoneChangesNothing",
	},
	{
		Name: "a job that GitHub gives as another one ends waits until it goes back",
		File: counted,
		Old:  "said.At.Add(ahead)",
		New:  "said.At",
		Test: "TestAJobGivenBeforeTheEndIsSeenIsServed",
	},
	{
		Name: "a number that nobody corrects starts a runner every two minutes",
		File: counted,
		Old:  "	return Number{Assigned: busy, At: at}",
		New:  "	return n",
		Test: "TestAStaleNumberStartsOneRunnerAndNotOneEachTwoMinutes",
	},
	{
		Name: "a job that has just come is forgotten when an idle runner goes",
		File: counted,
		Old:  " || at.Sub(n.At) < settles",
		Test: "TestAJobThatHasJustComeIsNotProvedAway",
	},
	{
		Name: "a cancelled job takes back the runner that another job waits for",
		File: counted,
		Old:  "over := t.Live - said.Assigned",
		New:  "over := t.Live + t.Settling - said.Assigned",
		Test: "TestACancelledJobStrandsNoOther/one_that_settles_is_apart",
	},
	{
		Name: "a runner with a job is taken back",
		File: counted,
		Old:  "			if r.Busy.IsZero() {",
		New:  "			if true {",
		Test: "TestACancelledJobStrandsNoOther/one_with_a_job_stays",
	},
	{
		Name: "a runner that may have a job is taken back before one that has no order",
		File: counted,
		Old:  "cmp.Or(cmp.Compare(ordered(a), ordered(b)), cmp.Compare(b.ID, a.ID))",
		New:  "cmp.Compare(b.ID, a.ID)",
		Test: "TestACancelledJobStrandsNoOther/no_order_goes_first",
	},
	{
		Name: "which runner is taken back depends on the order of the rows",
		File: counted,
		Old:  "cmp.Compare(b.ID, a.ID))",
		New:  "0)",
		Test: "TestTheSameStateHasTheSameAnswer",
	},
	{
		Name: "a runner is taken back as soon as it is ready",
		File: counted,
		Old:  "r.State == Ordered && now.Sub(r.Ordered) >= idleLimit",
		New:  "now.Sub(r.Ordered) >= idleLimit",
		Test: "TestACancelledJobStrandsNoOther/one_with_no_order_waits",
	},
	{
		Name: "an idle runner keeps its place for ever",
		File: counted,
		Old:  "now.Sub(r.Ordered) >= idleLimit",
		New:  "false",
		Test: "TestAnIdleRunnerIsTakenBackAtItsLimit",
	},
	{
		Name: "nobody looks when an idle runner comes to its limit",
		File: counted,
		Old:  "			t.Again = sooner(t.Again, r.Ordered.Add(idleLimit))\n",
		Test: "TestTheSameStateHasTheSameAnswer",
	},
	{
		Name: "two runners are taken back for one job that was cancelled",
		File: counted,
		Old:  "			over--\n		}\n	}\n",
		New:  "			_ = over\n		}\n	}\n",
		Test: "TestAnIdleRunnerIsTakenBackAtItsLimit",
	},
}

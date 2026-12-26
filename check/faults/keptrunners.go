// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	runnerRows   = "internal/state/runners.go"
	runnerLife   = "internal/state/life.go"
	runnerJobs   = "internal/state/jobs.go"
	cutRunners   = "TestAListThatIsCutEndsItsChange/runners"
	sizeFits     = "TestEachPartOfASizeHasToFit"
	placeHeld    = "TestARunnerHoldsItsPlaceUntilItIsGone"
	saysWhat     = "TestARunnerSaysWhatItIs"
	jobKept      = "TestAJobIsKeptWhateverOrderItsMessagesHave"
	lifeSteps    = "TestALifeHasNoOtherSteps"
	orderOnce    = "TestAnOrderLeavesOnce"
	seenAgain    = "TestWhatIsSeenAgainKeepsItsMoment"
	settlesLater = "TestOnlyAnOrderSettlesLater"
	gatewaySince = "TestAGatewayThatFailsSaysSinceWhen"
	jobLimit     = "TestTheWordsOfAJobAreHeldToALimit"
	setDeleted   = "TestASetIsDeletedAfterItsRunners"
)

func init() { List = append(List, keptRunners...) }

// keptRunners is what would let two runners have one place, count one that is
// over or forget one that is not, or lose since when something is so.
var keptRunners = []Fault{
	{
		Name: "a list of runners that was cut is told as if there were none",
		File: runnerRows,
		Old: `rows, err := v.q.OpenRunners(v.ctx)
	if err != nil {
		return nil, err`,
		New: `rows, err := v.q.OpenRunners(v.ctx)
	if err != nil {
		return nil, nil`,
		Test: cutRunners,
	},
	{
		Name: "a runner whose end nobody saw is told to have ended well",
		File: runnerRows,
		Old:  "if row.ExitCode.Valid {",
		New:  "if row.EndedAt != 0 {",
		Test: jobKept,
	},
	{
		Name: "a runner with no image gets a row",
		File: runnerRows,
		Old:  `n.Name == "" || n.Profile == "" || n.Image == ""`,
		New:  `n.Name == "" || n.Profile == ""`,
		Test: saysWhat,
	},
	{
		Name: "a runner that takes nothing gets a place",
		File: runnerRows,
		Old:  "n.Size.CPU <= 0 || n.Size.Memory <= 0 || n.Size.Swap < 0",
		New:  "n.Size == (Size{})",
		Test: saysWhat,
	},
	{
		Name: "a runner for a job is of no scale set",
		File: runnerRows,
		Old:  "if n.Set != 0 || n.Purpose != ForProof {",
		New:  "if n.Set != 0 {",
		Test: saysWhat,
	},
	{
		Name: "a runner passes the room of the machine",
		File: runnerRows,
		Old:  "part.takes > part.room-part.taken",
		New:  "part.takes > part.room",
		Test: placeHeld,
	},
	{
		Name: "a proof passes the room of the machine",
		File: runnerRows,
		Old:  "if !fits(n.Size, Size(taken), room) {",
		New:  "if !fits(n.Size, Size(taken), room) && n.Purpose != ForProof {",
		Test: placeHeld,
	},
	{
		Name: "a size with no swap waits for the swap of the others",
		File: runnerRows,
		Old:  "part.takes > 0 && part.takes > part.room-part.taken",
		New:  "part.takes > part.room-part.taken",
		Test: sizeFits,
	},
	{
		Name: "a runner that is not there is told as a failure of the store",
		File: runnerRows,
		Old:  "errors.Is(err, sql.ErrNoRows)",
		New:  "errors.Is(err, sql.ErrTxDone)",
		Test: lifeSteps,
	},
	{
		Name: "an order goes to a runner that GitHub gave no number",
		File: runnerLife,
		Old:  "if number < 1 {",
		New:  "if number < 0 {",
		Test: orderOnce,
	},
	{
		Name: "an order has no end",
		File: runnerLife,
		Old:  "if !deadline.After(tx.now) {",
		New:  "if deadline.Before(tx.now) && !deadline.IsZero() {",
		Test: orderOnce,
	},
	{
		Name: "a proof gets an order",
		File: runnerLife,
		Old:  "if Purpose(row.Purpose) == ForProof {",
		New:  `if row.Purpose == "" {`,
		Test: orderOnce,
	},
	{
		Name: "an order leaves twice",
		File: runnerLife,
		Old:  "tx.runnerIn(id, RunnerReady)",
		New:  "tx.runnerIn(id, RunnerReady, RunnerOrdered)",
		Test: orderOnce,
	},
	{
		Name: "a runner that is busy says each time that it has just begun",
		File: runnerLife,
		Old:  "tx.since(row.BusyAt)",
		New:  "stamp(tx.now)",
		Test: seenAgain,
	},
	{
		Name: "a runner that left is told to have left once more",
		File: runnerLife,
		Old:  "tx.since(row.LeftAt)",
		New:  "stamp(tx.now)",
		Test: seenAgain,
	},
	{
		Name: "a runner that GitHub was never asked for is looked for there",
		File: runnerLife,
		Old:  "if RunnerState(row.State) == RunnerCreating || Purpose(row.Purpose) == ForProof {",
		New:  "if Purpose(row.Purpose) == ForProof {",
		Test: settlesLater,
	},
	{
		Name: "a runner whose answer was lost stays at GitHub",
		File: runnerLife,
		Old:  "if RunnerState(row.State) == RunnerCreating || Purpose(row.Purpose) == ForProof {",
		New:  "if row.OrderedAt == 0 {",
		Test: settlesLater,
	},
	{
		Name: "a runner with no order counts after its end",
		File: runnerLife,
		Old:  "if row.OrderedAt == 0 || end.NoJob && !hadJob(*row) {",
		New:  "if end.NoJob && !hadJob(*row) {",
		Test: settlesLater,
	},
	{
		Name: "a runner that never had a job hides the next one",
		File: runnerLife,
		Old:  "if row.OrderedAt == 0 || end.NoJob && !hadJob(*row) {",
		New:  "if row.OrderedAt == 0 {",
		Test: settlesLater,
	},
	{
		Name: "a runner that said that it has a job is taken for an idle one",
		File: runnerLife,
		Old:  `row.BusyAt != 0 || row.JobJSON != "{}"`,
		New:  `row.JobJSON != "{}"`,
		Test: settlesLater,
	},
	{
		Name: "a job that GitHub gave is forgotten when its runner said nothing",
		File: runnerLife,
		Old:  `row.BusyAt != 0 || row.JobJSON != "{}"`,
		New:  "row.BusyAt != 0",
		Test: settlesLater,
	},
	{
		Name: "a runner frees its place before it ends",
		File: runnerLife,
		Old:  "row.GoneAt = stamp(tx.now) }, RunnerEnded)",
		New:  "row.GoneAt = stamp(tx.now) }, RunnerOrdered, RunnerEnded)",
		Test: lifeSteps,
	},
	{
		Name: "a step that is seen again begins anew",
		File: runnerLife,
		Old:  "if err != nil || RunnerState(row.State) == to {",
		New:  "if err != nil {",
		Test: seenAgain,
	},
	{
		Name: "a step that is seen again is refused",
		File: runnerLife,
		Old:  "append(from, to)...",
		New:  "from...",
		Test: lifeSteps,
	},
	{
		Name: "a gateway that fails gets its ten minutes each time",
		File: runnerLife,
		Old:  "cut(why), tx.since(row.GatewaySince)",
		New:  "cut(why), stamp(tx.now)",
		Test: gatewaySince,
	},
	{
		Name: "a gateway fails and says nothing",
		File: runnerLife,
		Old:  `if why == "" {`,
		New:  "if id == 0 {",
		Test: gatewaySince,
	},
	{
		Name: "a late start of a job takes its result away",
		File: runnerJobs,
		Old: `job.Result = before.Result
		return job`,
		New:  "return job",
		Test: jobKept,
	},
	{
		Name: "the end of a job is lost while its runner still runs",
		File: runnerJobs,
		Old:  "row.SettledAt = tx.since(row.SettledAt)",
		New: `if row.EndedAt != 0 {
			row.SettledAt = tx.since(row.SettledAt)
		}`,
		Test: jobKept,
	},
	{
		Name: "a job that ends twice settles twice",
		File: runnerJobs,
		Old:  "tx.since(row.SettledAt)",
		New:  "stamp(tx.now)",
		Test: jobKept,
	},
	{
		Name: "the name of a job takes what it wants of the store",
		File: runnerJobs,
		Old:  "cut(job.Name)",
		New:  "job.Name",
		Test: jobLimit,
	},
	{
		Name: "the labels of a job take what they want of the store",
		File: runnerJobs,
		Old:  "job.Labels = cutLabels(job.Labels)",
		New:  "job.Labels = append([]string{}, job.Labels...)",
		Test: jobLimit,
	},
	{
		Name: "a scale set is deleted under its runner",
		File: scaleSets,
		Old:  "if stay > 0 {",
		New:  "if stay > 1 {",
		Test: setDeleted,
	},
	{
		Name: "a deleted scale set leaves jobs that nobody settles",
		File: scaleSets,
		Old:  "EndedBefore: math.MaxInt64",
		New:  "EndedBefore: math.MinInt64",
		Test: setDeleted,
	},
	{
		Name: "the whole history of a scale set is written again when it is deleted",
		File: scaleSets,
		Old:  "return tx.q.DeleteSet(tx.ctx, id)",
		New: `if _, err := tx.tx.ExecContext(tx.ctx, "UPDATE runners SET scale_set = 0 WHERE scale_set = ?", id); err != nil {
		return err
	}
	return tx.q.DeleteSet(tx.ctx, id)`,
		Test: setDeleted,
	},
}

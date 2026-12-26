// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	lentFaults = "internal/state/statetest/faults.go"
	lentSQLite = "internal/state/statetest/sqlite.go"
	lentFails  = "TestTheStoreFails/"
	lentStays  = "TestNothingStaysOfAChangeThatFails"
	lentDone   = "TestAChangeIsFoundByTheNextStartAlone/"
)

func init() { List = append(List, lent...) }

// lent is what would make the store of the tests fail in another way than a real
// one. A mistake of who uses it would then be seen first on somebody's disk.
var lent = []Fault{
	{
		Name: "a store that a test breaks goes on as if it were whole",
		File: "internal/state/internal/seam/seam.go",
		Old:  "	return b.put(sqlite)",
		New:  "	b.put(sqlite)\n	return sqlite",
		Test: lentFails + "until_it_is_mended",
		In:   "internal/state/statetest",
	},
	{
		Name: "a store that fails some times fails for ever",
		File: lentFaults,
		Old:  "b.times > 0 && b.came == b.skip+b.times {",
		New:  "b.times < 0 {",
		Test: lentFails + "some_times_and_then_no_more",
	},
	{
		Name: "the end of one failure of a store ends the next",
		File: lentFaults,
		Old:  "p.faults[call] == b {",
		New:  "p.faults[call] != nil {",
		Test: lentFails + "until_it_is_mended",
	},
	{
		Name: "a test that breaks each write in its turn breaks the first one alone",
		File: lentFaults,
		Old:  "b.came <= b.skip {",
		New:  "b.came < 0 {",
		Test: lentFails + "after_some_that_pass",
	},
	{
		Name: "a store that never answers does it at once",
		File: lentFaults,
		Old:  "		<-ctx.Done()\n		return ctx.Err()",
		New:  "		return context.DeadlineExceeded",
		Test: "TestAStoreThatNeverAnswersIsLeft/Writes",
	},
	{
		Name: "a test never sees a change that fails as it is kept",
		File: lentSQLite,
		Old:  "own != nil {",
		New:  "own != nil && t.late != nil {",
		Test: lentStays,
	},
	{
		Name: "a change that a test refuses stays",
		File: lentSQLite,
		Old:  "	t.Tx.Rollback() //nolint:errcheck // the test has the error that it asked for",
		New:  "	t.Tx.Commit() //nolint:errcheck // the test has the error that it asked for",
		Test: lentStays,
	},
	{
		Name: "a test never sees the end of a change whose read failed on its way",
		File: lentSQLite,
		Old:  "	c.tx.Rollback() //nolint:errcheck // the test has the error that it asked for\n",
		Test: "TestALentStoreFailsInTheMiddleOfARead/and_he_asks_for_nothing_more",
		In:   "internal/state",
	},
	{
		Name: "a store fails before the first row of a read, where it has it already",
		File: lentSQLite,
		Old:  "	if r.first {",
		New:  "	if r.Rows != nil {",
		Test: "TestALentStoreFailsInTheMiddleOfARead/and_he_goes_on",
		In:   "internal/state",
	},
	{
		Name: "a program finds a change that it was told is not there",
		File: lentSQLite,
		Old:  "	err := fault.answer(t.ctx)\n",
		New:  "	err := fault.answer(t.ctx)\n	if fault.form == done {\n		t.Tx.Commit()\n	}\n",
		Test: lentDone + "after_a_kill",
	},
	{
		Name: "the next start does not find what a disk had before it failed",
		File: lentSQLite,
		Old:  "t.conn.plan.lose(with, without)",
		New:  "if with != nil {\n			t.conn.plan.lose(without, without)\n		}",
		Test: lentDone + "after_a_kill",
	},
	{
		Name: "the next start finds a change that another one took the place of",
		File: lentFaults,
		Old:  "bytes.Equal(now, p.before) {",
		New:  "bytes.Equal(now, now) {",
		Test: lentDone + "but_for_one_that_was_kept_since",
	},
	{
		Name: "the next start does not find a change since another one wrote nothing",
		File: lentFaults,
		Old:  "!bytes.Equal(now, p.before) {",
		New:  "now != nil {",
		Test: lentDone + "also_after_one_that_wrote_nothing",
	},
	{
		Name: "a test breaks a commit as no disk does",
		File: lentFaults,
		Old:  " || fault.form == never && call == Commits {",
		New:  " {",
		Test: "TestAFaultThatSQLiteDoesNotHaveIsRefused",
	},
	{
		Name: "a store that a test has loses its connection each time that a call is left",
		File: lentSQLite,
		Old:  "	return &conn{connection: made.(connection), plan: c.plan}, nil",
		New: `	whole := &conn{connection: made.(connection), plan: c.plan}
	return struct {
		driver.Conn
		driver.ConnBeginTx
		driver.ExecerContext
		driver.QueryerContext
	}{whole, whole, whole, whole}, nil`,
		Test: "TestNothingIsLostBetween",
	},
}

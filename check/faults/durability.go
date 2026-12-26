// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	asking      = "internal/state/statements.go"
	endsAChange = "TestAStatementThatFailsEndsItsChange/that_gives_"
	fullDisk    = "TestAFullDiskLeavesTheStoreWhole/a_limit_of_the_system"
	longLook    = "TestALookThatStaysHoldsNobody"
)

func init() { List = append(List, durability...) }

// durability is what a store would lose, or keep by halves, on a day like any
// other: a kill, a disk that is full, and somebody who reads for long.
var durability = []Fault{
	{
		Name: "a change is told as done and is not kept",
		File: changing,
		Old:  "	if err := tx.Commit(); err != nil {",
		New:  "	if s.instance != \"\" {\n		return nil\n	}\n	if err := tx.Commit(); err != nil {",
		Test: "TestAKilledControllerLosesNothingThatItTold/alone",
	},
	{
		Name: "a change that had no room on the disk is told as done",
		File: changing,
		Old:  "err := tx.Commit(); err != nil {",
		New:  "err := tx.Commit(); err != nil && readOnly {",
		Test: fullDisk,
	},
	{
		Name: "a change that had no room on the disk does not say so",
		File: changing,
		Old:  "given.failed != nil {",
		New:  "given.failed != nil && readOnly {",
		Test: endsAChange + "nothing",
	},
	{
		Name: "a start on a full disk says that the disk fails",
		File: "internal/state/access.go",
		Old:  "case sqlite3.SQLITE_IOERR_SHMSIZE:",
		New:  "case -1:",
		Test: fullDisk,
	},
	{
		Name: "the half of a change that comes after a full disk is kept",
		File: asking,
		Old:  "	s.tx.Rollback() //nolint:errcheck // SQLite may have ended it already, and that is its error\n",
		Test: endsAChange + "nothing",
	},
	{
		Name: "a change goes on after a row that could not be written",
		File: asking,
		Old:  "	s.judge(row.Err())\n",
		Test: endsAChange + "a_row",
	},
	{
		Name: "a change goes on after rows that could not be written",
		File: asking,
		Old:  "s.tx.QueryContext(ctx, query, args...)\n	s.judge(err)\n",
		New:  "s.tx.QueryContext(ctx, query, args...)\n",
		Test: endsAChange + "rows",
	},
	{
		Name: "a change goes on after a read that failed on its way",
		File: asking,
		Old:  "	if s.undone.Load() {",
		New:  "	if s.undone.Load() && s.tx == nil {",
		Test: "TestAReadThatFailsOnItsWayEndsItsChange/and_he_asks_for_a_change",
	},
	{
		Name: "a command that reads for long holds the controller",
		File: addressed,
		Old:  `"journal_mode(wal)"`,
		New:  `"journal_mode(delete)"`,
		Test: longLook,
	},
	{
		Name: "the log of the store grows until it fills the disk",
		File: addressed,
		Old:  `"synchronous(full)", keys}`,
		New:  `"synchronous(full)", "wal_autocheckpoint(0)", keys}`,
		Test: longLook,
	},
}

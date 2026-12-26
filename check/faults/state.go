// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	stateOpen = "internal/state/open.go"
	addressed = "internal/state/address.go"
	locked    = "internal/state/lock.go"
	changing  = "internal/state/update.go"
	unended   = "TestAnErrorLeavesNothingBehind"
)

func init() { List = append(List, state...) }

// state is what would change a file that is not ours, lose what was told as
// done, or let two controllers write in one folder.
var state = []Fault{
	{
		Name: "a start makes a file in a volume of 1.x",
		File: stateOpen,
		Old:  "	if err := version1.Volume(dir); err != nil {",
		New: `	if by.locks {
		if lock, err := hold(dir); err == nil {
			defer release(lock)
		}
	}
	if err := version1.Volume(dir); err != nil {`,
		Test: "TestNoDoorOpensAVolumeOfVersionOne/open",
	},
	{
		Name: "a command that only reads calls a volume of 1.x an empty one",
		File: stateOpen,
		Old:  "err := version1.Volume(dir); err != nil {",
		New:  "err := version1.Volume(dir); err != nil && by.mode != reads {",
		Test: "TestNoDoorOpensAVolumeOfVersionOne/read_only",
	},
	{
		Name: "a command leaves the file of the lock in a folder that is the wrong one",
		File: stateOpen,
		Old:  "	if by.mode != makes {",
		New:  "	if !by.locks {",
		Test: "TestOnlyOneDoorMakesAStore/existing",
	},
	{
		Name: "a command beside the controller makes a store of its own",
		File: stateOpen,
		Old:  "door{mode: writes}",
		New:  "door{mode: makes}",
		Test: "TestOnlyOneDoorMakesAStore/beside",
	},
	{
		Name: "the file of another program is changed before it is judged",
		File: stateOpen,
		Old:  "numbers(ctx, path, reads)",
		New:  "numbers(ctx, path, writes)",
		Test: "TestAForeignFileIsNotTouched/another_database/open",
	},
	{
		Name: "a store is told by its number, with no look at whose it is",
		File: stateOpen,
		Old:  "id != mark || form < 1",
		New:  "form < 1",
		Test: "TestAForeignFileIsNotTouched/the_form_of_another_program/open",
	},
	{
		Name: "a store of a newer version is opened",
		File: stateOpen,
		Old:  "case form > known:",
		New:  "case form < known:",
		Test: "TestANewerFormIsRefused/open",
	},
	{
		Name: "a start that was cut leaves a file that no start takes again",
		File: stateOpen,
		Old:  "	return s.Update(ctx, func(tx *Tx) error {",
		New: `	if _, err := s.db.ExecContext(ctx, fmt.Sprintf("PRAGMA application_id = %d", mark)); err != nil {
		return err
	}
	return s.Update(ctx, func(tx *Tx) error {`,
		Test: "TestAStoreHalfMadeBeginsAgain",
	},
	{
		Name: "a store says an instance that is not the one it keeps",
		File: stateOpen,
		Old:  "s.instance, err = v.q.Instance(v.ctx)",
		New: `_, err = v.q.Instance(v.ctx)
		s.instance = "b7f3c1d2"`,
		Test: "TestEveryColumnIsWrittenAndRead/host.instance",
	},
	{
		Name: "a folder with a sign in its name gets the store of another",
		File: addressed,
		Old:  `(&url.URL{Scheme: "file", Path: path, RawQuery: ask.Encode()}).String()`,
		New:  `"file:" + path + "?" + ask.Encode()`,
		Test: "TestAnyFolderHoldsAStore/a_percent",
	},
	{
		Name: "a relative folder is taken for the name of a server",
		File: addressed,
		Old:  "filepath.Abs(path)",
		New:  "filepath.Clean(path), error(nil)",
		Test: "TestAnyFolderHoldsAStore/a_space",
	},
	{
		Name: "a change reads first, and is refused when another wrote meanwhile",
		File: addressed,
		Old:  `"immediate"`,
		New:  `"deferred"`,
		Test: "TestAWriterWaitsBeforeItReads",
	},
	{
		Name: "a power cut takes back what was told as done",
		File: addressed,
		Old:  `"synchronous(full)"`,
		New:  `"synchronous(normal)"`,
		Test: "TestEveryConnectionIsDurable",
	},
	{
		Name: "two controllers write in one folder",
		File: locked,
		Old:  "syscall.LOCK_EX",
		New:  "syscall.LOCK_SH",
		Test: "TestOneControllerHoldsAVolume",
	},
	{
		Name: "a controller of 1.x and one of version 2 write in one folder",
		File: locked,
		Old:  "filepath.Join(dir, LockFile)",
		New:  `filepath.Join(dir, "state.lock")`,
		Test: "TestVersionOneAndThisOneShareALock",
		In:   "test/consistency",
	},
	{
		Name: "a change stays though its caller ended it with an error",
		File: changing,
		Old:  "		return err\n	}\n	if err := tx.Commit()",
		New:  "		_ = tx.Commit()\n		return err\n	}\n	if err := tx.Commit()",
		Test: unended + "/an_error",
	},
	{
		Name: "a panic in one change stops every later one",
		File: changing,
		Old: `	defer cancel()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: readOnly})
	if err != nil {
		return fmt.Errorf("begin a transaction: %w", err)
	}
	// Before the answer, also after a panic: the end of the context would do it
	// too, but a moment later.
	defer tx.Rollback() //nolint:errcheck // after a commit there is nothing to undo, and that is its error
`,
		New: `	ctx = context.WithoutCancel(ctx)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: readOnly})
	if err != nil {
		return fmt.Errorf("begin a transaction: %w", err)
	}
`,
		Test: unended + "/a_panic",
	},
	{
		Name: "a store that does not answer holds its caller for ever",
		File: changing,
		Old:  "context.WithTimeout(ctx, limit)",
		New:  "context.WithCancel(ctx)",
		Test: "TestAStoreThatDoesNotAnswerIsLeft/with_more_to_ask",
	},
	{
		Name: "a look at the store waits for whoever writes",
		File: changing,
		Old:  "s.transact(ctx, true,",
		New:  "s.transact(ctx, false,",
		Test: "TestAReaderWaitsForNobody",
	},
	{
		Name: "a start that was cut as it made the file leaves one that no start takes again",
		File: stateOpen,
		Old:  "numbers(ctx, path, alone)",
		New:  "numbers(ctx, path, reads)",
		Test: "TestAFileHalfMadeBeginsAgain/open",
	},
	{
		Name: "a store behind a link has two controllers",
		File: stateOpen,
		Old:  "case !file.Mode().IsRegular():",
		New:  "case file.IsDir():",
		Test: "TestALinkIsNoStore/open",
	},
	{
		Name: "a controller starts with a store that it cannot change",
		File: stateOpen,
		Old:  "	if mode != reads {",
		New:  "	if mode == reads {",
		Test: "TestADoorThatWritesGivesAStoreThatTakesChanges/open/the_file",
	},
	{
		Name: "a command that only reads does not say that it lacks a permission",
		File: stateOpen,
		Old:  "because(path, err)",
		New:  "err",
		Test: "TestADoorThatWritesGivesAStoreThatTakesChanges/read_only/the_folder",
	},
	{
		Name: "a controller enters while the one before still writes",
		File: stateOpen,
		Old:  "	s.running.Lock()\n	defer s.running.Unlock()\n",
		New:  "",
		Test: "TestAControllerWaitsForTheLastChange",
	},
	{
		Name: "a program that was just started keeps the next controller out",
		File: locked,
		Old:  "syscall.Flock(int(f.Fd()), syscall.LOCK_UN), ",
		New:  "",
		Test: "TestALockEndsWithItsStore",
	},
}

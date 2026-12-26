// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	movingOn   = "internal/state/forms.go"
	copying    = "internal/state/copy.go"
	removing   = "internal/state/remove.go"
	judgesCopy = "TestACopyIsSoundBeforeItHasItsName/"
	cutMove    = "TestAMoveThatIsCutIsRunAgain/"
	cutRemoval = "TestARemovalThatIsCutIsRunAgain/"
	oneStays   = "TestOneCopyStays"
	noWayBack  = "TestOnlyACopyThatHelpsIsNamed/"
	goingBack  = "TestACopyGivesTheFormerStoreBack"
	onTheDisk  = "TestACopyIsOnTheDiskBeforeTheStoreMoves"
)

func init() { List = append(List, forward...) }

// forward is what would lose a store when a new version moves it, leave no way
// back to the former one, or leave a part of it after an uninstall.
var forward = []Fault{
	{
		Name: "a store that is moved by several forms stays between two of them",
		File: movingOn,
		Old: `		if _, err := tx.ExecContext(ctx, form); err != nil {
			return fmt.Errorf("form %d: %w", has+i+1, err)
		}
`,
		New: `		if _, err := tx.ExecContext(ctx, form+fmt.Sprintf("; PRAGMA user_version = %d; COMMIT; BEGIN IMMEDIATE", has+i+1)); err != nil {
			return fmt.Errorf("form %d: %w", has+i+1, err)
		}
`,
		Test: "TestAMoveIsWholeOrNothing",
	},
	{
		Name: "a refusal names another form than the one that fails",
		File: movingOn,
		Old:  "has+i+1, err)",
		New:  "has+i, err)",
		Test: "TestAMoveIsWholeOrNothing",
	},
	{
		Name: "a store says that it moved before it did",
		File: movingOn,
		Old:  "	for i, form := range forms[has:] {",
		New: `	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d; COMMIT; BEGIN IMMEDIATE", len(forms))); err != nil {
		return err
	}
	for i, form := range forms[has:] {`,
		Test: cutMove + "it_is_half_done",
	},
	{
		Name: "a store moves with no copy",
		File: movingOn,
		Old:  "err := keep(ctx, path, has, len(forms)); err != nil",
		New:  "err := ctx.Err(); err != nil",
		Test: "TestAStoreMovesForward",
	},
	{
		Name: "the copy lacks a change that was told as done",
		File: movingOn,
		Old: `	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // after a commit there is nothing to undo, and that is its error
	// From here on nobody else writes, so the copy lacks nothing that was told as
	// done.
	if err := keep(ctx, path, has, len(forms)); err != nil {
		return fmt.Errorf("copy it first: %w", err)
	}
`,
		New: `	if err := keep(ctx, path, has, len(forms)); err != nil {
		return fmt.Errorf("copy it first: %w", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
`,
		Test: "TestAMoveLosesNoChange",
	},
	{
		Name: "the copy lacks what is still in the log",
		File: copying,
		Old:  "	db, err := connect(path, reads)\n	if err != nil {\n		return err\n	}\n	defer db.Close()\n	if _, err := db.ExecContext",
		New:  "	db, err := connect(path, alone)\n	if err != nil {\n		return err\n	}\n	defer db.Close()\n	if _, err := db.ExecContext",
		Test: "TestAMoveLosesNoChange",
	},
	{
		Name: "a move that is refused leaves a copy on a disk that it filled",
		File: movingOn,
		Old:  "return errors.Join(err, forget(copyBefore(path, len(forms))))",
		New:  "return err",
		Test: "TestAMoveIsWholeOrNothing",
	},
	{
		Name: "a store that is larger than the folder of temporary files never moves",
		File: addressed,
		Old:  `"busy_timeout(5000)", "temp_store(memory)"`,
		New:  `"busy_timeout(5000)"`,
		Test: "TestAMoveIsDurableAndJudgesNoKey",
	},
	{
		Name: "a table that is made again empties what points at it",
		File: movingOn,
		Old:  "connect(path, moves)",
		New:  "connect(path, writes)",
		Test: "TestAMoveEmptiesNoReference",
	},
	{
		Name: "a move leaves rows that point at nothing",
		File: movingOn,
		Old: `	case err == nil:
		return fmt.Errorf("it would leave a row of %s that points at none of %s", from, to)
	case !errors.Is(err, sql.ErrNoRows):`,
		New:  "	case err != nil && !errors.Is(err, sql.ErrNoRows):",
		Test: "TestAMoveLeavesNoReferenceToNothing",
	},
	{
		Name: "a store that takes long to move never does",
		File: movingOn,
		Old:  "	db, err := connect(path, moves)",
		New:  "	ctx, cancel := context.WithTimeout(ctx, limit)\n	defer cancel()\n	db, err := connect(path, moves)",
		Test: "TestAMoveHasTheTimeThatItNeeds",
	},
	{
		Name: "a command moves the store under the controller",
		File: stateOpen,
		Old:  "	case former && mode != makes:",
		New:  "	case former && mode == reads:",
		Test: "TestOnlyTheControllerMovesAStore/beside",
	},
	{
		Name: "a command of the former version writes in a store that has moved on",
		File: changing,
		Old:  "	if form != s.form {",
		New:  "	if form < s.form {",
		Test: "TestAStoreThatMovedOnIsLeft",
	},
	{
		Name: "half a copy has the name of a whole one",
		File: copying,
		Old:  "half := whole + unjudged",
		New:  "half := whole",
		Test: cutMove + "the_copy_is_judged",
	},
	{
		Name: "a copy that is damaged is taken for a way back",
		File: copying,
		Old:  `if found != "ok" {`,
		New:  `if found == "" {`,
		Test: judgesCopy + "a_value_that_was_lost",
	},
	{
		Name: "a copy that fails takes away the one of a former try",
		File: copying,
		Old:  "err := forget(half, half+\"-journal\"); err != nil",
		New:  "err := forget(whole, half, half+\"-journal\"); err != nil",
		Test: judgesCopy + "a_page_that_was_lost",
	},
	{
		Name: "a copy that failed stays on a disk that it filled",
		File: copying,
		Old:  "	defer func() { err = errors.Join(err, forget(half, half+\"-journal\")) }()\n",
		Test: judgesCopy + "a_page_that_was_lost",
	},
	{
		Name: "a copy of another form is taken for a way back",
		File: copying,
		Old:  "id != mark || has != form",
		New:  "id != mark",
		Test: "TestWhatIsNoCopyIsRefused",
	},
	{
		Name: "a file of another program is taken for a copy",
		File: copying,
		Old:  "id != mark || has != form",
		New:  "has != form",
		Test: "TestWhatIsNoCopyIsRefused",
	},
	{
		Name: "a second try keeps the copy of the first, and loses what came between",
		File: copying,
		Old:  "	half := whole + unjudged\n",
		New: `	if _, err := os.Lstat(whole); err == nil {
		return nil
	}
	half := whole + unjudged
`,
		Test: "TestASecondTryCopiesAgain",
	},
	{
		Name: "what a cut left stops every later move",
		File: copying,
		Old:  "	if err := forget(half, half+\"-journal\"); err != nil {\n		return err\n	}\n",
		Test: cutMove + "the_copy_is_judged",
	},
	{
		Name: "a power cut leaves the name of a copy with nothing in it",
		File: copying,
		Old:  "err := toDisk(half); err != nil",
		New:  "err := ctx.Err(); err != nil",
		Test: onTheDisk,
	},
	{
		Name: "a power cut leaves a store that moved and no copy",
		File: copying,
		Old:  "	return toDisk(filepath.Dir(whole))",
		New:  "	return nil",
		Test: onTheDisk,
	},
	{
		Name: "a copy goes to a file that a relative folder names",
		File: copying,
		Old:  "whole, err := filepath.Abs(copyBefore(path, next))",
		New:  "whole, err := copyBefore(path, next), error(nil)",
		Test: "TestACopyStaysInItsFolder",
	},
	{
		Name: "who goes back is not told how",
		File: copying,
		Old:  "err != nil || id != mark || has > known",
		New:  "err != nil || id != mark || has >= known",
		Test: goingBack,
	},
	{
		Name: "who goes back is told to take a copy that his version refuses too",
		File: copying,
		Old:  "err != nil || id != mark || has > known",
		New:  "err != nil || id != mark || has < 1",
		Test: noWayBack + "a_copy_of_a_form_between",
	},
	{
		Name: "who goes back is told to take the file of another program",
		File: copying,
		Old:  "err != nil || id != mark || has > known",
		New:  "err != nil || id == mark && has > known",
		Test: noWayBack + "a_file_of_somebody",
	},
	{
		Name: "each version leaves a copy more",
		File: copying,
		Old:  "b.half || b.next < form",
		New:  "b.half",
		Test: oneStays,
	},
	{
		Name: "a version takes away what a newer one keeps",
		File: copying,
		Old:  "b.half || b.next < form",
		New:  "b.half || b.next != form",
		Test: oneStays,
	},
	{
		Name: "what a cut left stays for ever",
		File: copying,
		Old:  "b.half || b.next < form",
		New:  "!b.half && b.next < form",
		Test: "TestWhatACutLeftIsNoCopy/the_former_version",
	},
	{
		Name: "an uninstall leaves the copies",
		File: removing,
		Old:  "		rest = append(rest, b.path)\n",
		New:  "		_ = b\n",
		Test: "TestNothingStaysOfAStoreThatIsRemoved",
	},
	{
		Name: "an uninstall that was cut leaves copies that no other can find",
		File: removing,
		Old:  "[][]string{rest, {s.path}}",
		New:  "[][]string{{s.path}, rest}",
		Test: cutRemoval + "before_the_store_goes",
	},
	{
		Name: "a power cut brings back a part of what an uninstall took away",
		File: removing,
		Old:  "errors.Join(forget(step...), toDisk(dir))",
		New:  "forget(step...)",
		Test: cutRemoval + "when_it_is_gone",
	},
	{
		Name: "an uninstall that ended well says that it failed",
		File: stateOpen,
		Old:  "		s.lock = nil\n",
		Test: "TestNothingStaysOfAStoreThatIsRemoved",
	},
	{
		Name: "an uninstall takes the store from under a command that runs beside",
		File: removing,
		Old:  "	if busy {",
		New:  "	if busy && moved < 0 {",
		Test: "TestAStoreThatIsReadIsNotRemoved",
	},
	{
		Name: "a command beside the controller removes its store",
		File: removing,
		Old:  "	if s.lock == nil {",
		New:  "	if s.db == nil {",
		Test: "TestOnlyWhoKeepsTheControllersOutRemovesAStore",
	},
	{
		Name: "a controller starts in a store that is being removed",
		File: removing,
		Old:  "	return errors.Join(s.remove(ctx), s.end())",
		New: `	lock := s.lock
	s.lock = nil
	return errors.Join(release(lock), s.remove(ctx), s.end())`,
		Test: "TestNothingStaysOfAStoreThatIsRemoved",
	},
	{
		Name: "a store is removed while a change of it goes on",
		File: removing,
		Old:  "	s.running.Lock()\n	defer s.running.Unlock()\n",
		Test: "TestARemovalWaitsForTheLastChange",
	},
}

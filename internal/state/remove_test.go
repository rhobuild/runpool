// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// uninstall enters as the last command of all does.
var uninstall = knows(door{mode: writes, locks: true}, first, second)

// uninstalling gives a store with all that may be beside it: it moved, a later
// try of another version was cut, and a command that reads has it open.
func uninstalling(t *testing.T) (*Store, string) {
	t.Helper()
	dir := lived(t, first)
	closed(t, enter(t, controller(first, second), dir))
	for _, name := range []string{File + "-journal", "before-form-3.db", "before-form-4.db.partial", "before-form-4.db.partial-journal"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := enter(t, uninstall, dir)
	enter(t, knows(door{mode: reads}, first, second), dir)
	has(t, dir, File, File+"-wal", File+"-shm", File+"-journal", LockFile,
		"before-form-2.db", "before-form-3.db", "before-form-4.db.partial", "before-form-4.db.partial-journal")
	return s, dir
}

func TestNothingStaysOfAStoreThatIsRemoved(t *testing.T) {
	s, dir := uninstalling(t)
	onDisk(t, func(string) error {
		wants(t, refused(t, Open, dir), ErrLocked)
		return nil
	})
	if err := s.Remove(t.Context()); err != nil {
		t.Fatal(err)
	}
	has(t, dir, LockFile)
	if err := s.Close(); err != nil {
		t.Errorf("to close it after that gives %v", err)
	}
	if got := enter(t, Open, dir).Instance(); got == "lived" {
		t.Error("the next store has the instance of the one that was removed")
	}
}

// TestARemovalThatIsCutIsRunAgain ends one where the disk fails, which leaves
// what a kill at that point does.
func TestARemovalThatIsCutIsRunAgain(t *testing.T) {
	cut := errors.New("cut")
	for name, test := range map[string]struct {
		at     int
		left   []string
		second error
	}{
		"before the store goes": {at: 1, left: []string{File, LockFile}},
		"when it is gone":       {at: 2, left: []string{LockFile}, second: ErrNoState},
	} {
		t.Run(name, func(t *testing.T) {
			s, dir := uninstalling(t)
			waits := 0
			onDisk(t, func(string) error {
				if waits++; waits == test.at {
					return cut
				}
				return nil
			})
			wants(t, s.Remove(t.Context()), cut)
			has(t, dir, test.left...)
			again, err := uninstall(t.Context(), dir)
			if test.second != nil {
				wants(t, err, test.second)
				return
			}
			if err != nil || again.Instance() != "lived" {
				t.Fatalf("the store that is left is not whole: %v", err)
			}
			if err := again.Remove(t.Context()); err != nil {
				t.Fatal(err)
			}
			has(t, dir, LockFile)
		})
	}
}

// TestAStoreThatIsReadIsNotRemoved: another program that looks at a former moment,
// with no limit, keeps the last change out of the file. So nothing goes, and all
// of it is there when that one has ended.
func TestAStoreThatIsReadIsNotRemoved(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir := lived(t.T, form1)
		s, other := enter(t.T, doors(form1)["existing"], dir), enter(t.T, doors(form1)["read only"], dir)
		looks, err := other.db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := looks.Exec("SELECT * FROM host"); err != nil {
			t.Fatal(err)
		}
		update(t.T, s, func(tx *Tx) error { return rename(tx, "the last change") })
		if err := s.Remove(t.Context()); err == nil || !strings.Contains(err.Error(), "another command reads the state") {
			t.Errorf("to remove it gives %v", err)
		}
		if err := looks.Rollback(); err != nil {
			t.Error(err)
		}
		again := enter(t.T, doors(form1)["existing"], dir)
		if got := again.Instance(); got != "the last change" {
			t.Errorf("the store has the instance %q", got)
		}
		if err := again.Remove(t.Context()); err != nil {
			t.Error(err)
		}
	})
}

func TestOnlyWhoKeepsTheControllersOutRemovesAStore(t *testing.T) {
	dir := lived(t, form1)
	for _, name := range []string{"beside", "read only"} {
		if err := enter(t, doors(form1)[name], dir).Remove(t.Context()); err == nil {
			t.Errorf("%s: it was removed", name)
		}
	}
	if got := enter(t, controller(form1), dir).Instance(); got != "lived" {
		t.Errorf("the store has the instance %q", got)
	}
}

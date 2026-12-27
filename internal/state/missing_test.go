// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// without is what may have become of a store that is not there.
var without = map[string]func(path string) error{
	"no store": os.Remove, "an empty one": func(path string) error { return os.Truncate(path, 0) },
}

// TestNobodyBeginsBesideACopy starts where the store is gone, or was cut to
// nothing, and its copy is there, as between two steps of whoever goes back. No
// version makes another instance there, or takes the copy away, and no command says
// that there was never a store.
func TestNobodyBeginsBesideACopy(t *testing.T) {
	ways := doors(first, second)
	ways["the former version"], ways["the next one"] = controller(first), controller(first, second, third)
	for name, by := range ways {
		serves := by
		if _, product := openers[name]; product { // no command moves the copy to the form that it needs
			serves = ways["open"]
		}
		for kind, end := range without {
			t.Run(name+"/"+kind, func(t *testing.T) {
				dir := lived(t, first)
				closed(t, enter(t, controller(first, second), dir))
				if err := end(filepath.Join(dir, File)); err != nil {
					t.Fatal(err)
				}
				before := contents(t, dir)
				err := refused(t, by, dir)
				wants(t, err, ErrOnlyCopy)
				for _, step := range []string{"rename before-form-2.db to state.db", "to begin as a new instance, move it away"} {
					if !strings.Contains(err.Error(), step) {
						t.Errorf("the refusal does not say %q: %v", step, err)
					}
				}
				unchanged(t, dir, before)
				goBack(t, dir, "before-form-2.db")
				if got := enter(t, serves, dir).Instance(); got != "lived" {
					t.Errorf("the copy gives the instance %q", got)
				}
			})
		}
	}
}

// TestTheLastCopyIsNamed, since it lacks the least. What was cut as it was written
// is no copy, and a store begins beside it.
func TestTheLastCopyIsNamed(t *testing.T) {
	made := contents(t, lived(t, first))[File]
	dir := folder(t, map[string]string{"before-form-9.db": made, "before-form-10.db": made, "before-form-11.db": made, "before-form-12.db.partial": made})
	err := refused(t, controller(first), dir)
	wants(t, err, ErrOnlyCopy)
	if !strings.Contains(err.Error(), "rename before-form-11.db to state.db") {
		t.Errorf("the refusal does not name the last: %v", err)
	}
	enter(t, controller(first), folder(t, map[string]string{"before-form-12.db.partial": made}))
}

// TestACopyThatIsNoStateIsNoWayOn: under the name of the store an empty one would be
// taken for none.
func TestACopyThatIsNoStateIsNoWayOn(t *testing.T) {
	other := t.TempDir()
	byHand(t, other, "PRAGMA user_version = 1; CREATE TABLE notes (text TEXT)")
	unfinished := t.TempDir()
	byHand(t, unfinished, "PRAGMA application_id = 0x52554E50")
	for name, text := range map[string]string{
		"an empty one": "", "a text": strings.Repeat("a text of somebody\n", 100),
		"another database": contents(t, other)[File], "our mark with no form": contents(t, unfinished)[File],
	} {
		t.Run(name, func(t *testing.T) {
			dir := folder(t, map[string]string{"before-form-2.db": text})
			before := contents(t, dir)
			err := refused(t, controller(first, second), dir)
			wants(t, err, ErrOnlyCopy)
			if strings.Contains(err.Error(), "rename") || !strings.Contains(err.Error(), "before-form-2.db does not open") {
				t.Errorf("the refusal does not say what the copy is: %v", err)
			}
			unchanged(t, dir, before)
		})
	}
}

// TestNobodyBeginsBesideALog, which has what a killed controller changed last. With
// a copy there too, the steps to go on from it would delete the log.
func TestNobodyBeginsBesideALog(t *testing.T) {
	made := lived(t, form1)
	former := contents(t, made)[File]
	update(t, enter(t, controller(form1), made), func(tx *Tx) error { return rename(tx, "in the log") })
	killed := contents(t, made)
	for name, by := range doors(form1) {
		for kind, end := range without {
			t.Run(name+"/"+kind, func(t *testing.T) {
				dir := folder(t, killed)
				if err := errors.Join(end(filepath.Join(dir, File)), os.WriteFile(filepath.Join(dir, "before-form-2.db"), []byte(former), 0o600)); err != nil {
					t.Fatal(err)
				}
				before := contents(t, dir)
				err := refused(t, by, dir)
				wants(t, err, ErrOnlyLog)
				if !strings.Contains(err.Error(), "state.db-wal") {
					t.Errorf("the refusal does not name the log: %v", err)
				}
				unchanged(t, dir, before)
			})
		}
	}
}

// TestAStartThatIsCutInItsLogBeginsAgain: the store is in the log before it is
// whole, and that log is of nobody.
func TestAStartThatIsCutInItsLogBeginsAgain(t *testing.T) {
	made := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(made, File))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	// With no room in memory the change is in the log before its end.
	if _, err := db.Exec("PRAGMA journal_mode = WAL; PRAGMA cache_size = 1; BEGIN;" + form1); err != nil {
		t.Fatal(err)
	}
	cut := contents(t, made)
	if len(cut[File+"-wal"]) == 0 {
		t.Fatal("nothing is in the log")
	}
	for name, by := range openers {
		if name != "open" {
			wants(t, refused(t, by, folder(t, cut)), ErrNoState)
		}
	}
	closed(t, enter(t, Open, folder(t, cut)))
}

// TestAYoungStoreNeedsNoLog: whoever has the file of a store alone has its
// instance, also when nothing but the first start has emptied the log.
func TestAYoungStoreNeedsNoLog(t *testing.T) {
	dir := t.TempDir()
	s := enter(t, Open, dir)
	live(t, s)
	other := t.TempDir()
	copied(t, dir, other)
	if got := enter(t, Open, other).Instance(); got != s.Instance() {
		t.Errorf("the instance is %q; want %q", got, s.Instance())
	}
}

// TestAFolderThatIsNotListedIsRefused: a copy may be in it.
func TestAFolderThatIsNotListedIsRefused(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root lists every folder")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o300); err != nil {
		t.Fatal(err)
	}
	_, err := Open(t.Context(), dir)
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	wants(t, err, fs.ErrPermission)
	has(t, dir, LockFile)
}

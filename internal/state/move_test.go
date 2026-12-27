// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"database/sql/driver"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"modernc.org/sqlite"
)

// The forms of three versions. Each says where it is by the function point, so a
// test can act there. SQLite asks the one of the index as it judges the copy.
var (
	first = form1 + `
CREATE TABLE points (name TEXT NOT NULL) STRICT;
CREATE INDEX points_judged ON points (point(name));
INSERT INTO points VALUES ('the copy is judged');`
	second = `
SELECT point('it begins');
ALTER TABLE host ADD COLUMN note TEXT NOT NULL DEFAULT 'moved';
SELECT point('it is half done');
CREATE TABLE second (id INTEGER PRIMARY KEY) STRICT;`
	third = `
CREATE TABLE third (id INTEGER PRIMARY KEY) STRICT;
SELECT point('it is not ended');`
)

// at is told of each point. The program of a test does nothing there, until a
// test puts another in its place.
var at = func(string) error { return nil }

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("point", 1, func(_ *sqlite.FunctionContext, name []driver.Value) (driver.Value, error) {
		return int64(1), at(name[0].(string))
	})
}

func atPoint(t *testing.T, do func(point string) error) {
	t.Helper()
	nothing := at
	at = do
	t.Cleanup(func() { at = nothing })
}

// copies says whether a move writes its copy now. SQLite asks the point of the index of
// first also as it judges the store, before the move.
func copies(dir string) bool {
	half, err := filepath.Glob(filepath.Join(dir, "*"+unjudged))
	return err == nil && len(half) > 0
}

// cutInItsMove is a controller that is killed at one point of its move.
func cutInItsMove(ctx context.Context, dir string, args []string) error {
	at = func(point string) error {
		if point != args[0] || point == "the copy is judged" && !copies(dir) {
			return nil
		}
		for { // The signal may come a moment later, and nobody may write meanwhile.
			if err := syscall.Kill(os.Getpid(), syscall.SIGKILL); err != nil {
				return err
			}
		}
	}
	_, err := controller(first, second, third)(ctx, dir)
	return fmt.Errorf("it was not killed: %w", err)
}

// controller is Open of the version that knows these forms.
func controller(forms ...string) opener { return knows(door{mode: makes, locks: true}, forms...) }

func knows(by door, forms ...string) opener {
	return func(ctx context.Context, dir string) (*Store, error) { return open(ctx, dir, by, forms) }
}

// doors are the ways in of the version that knows these forms, where openers are
// those of the product, which will know more of them.
func doors(forms ...string) map[string]opener {
	return map[string]opener{
		"open": controller(forms...), "existing": knows(door{mode: writes, locks: true}, forms...),
		"beside": knows(door{mode: writes}, forms...), "read only": knows(door{mode: reads}, forms...),
	}
}

// lived gives the folder of a store that a version made and that says "lived".
func lived(t *testing.T, forms ...string) string {
	t.Helper()
	dir := t.TempDir()
	s := enter(t, controller(forms...), dir)
	update(t, s, func(tx *Tx) error { return rename(tx, "lived") })
	closed(t, s)
	return dir
}

// holds asks one value of a store, of any table that it may have.
func holds(t *testing.T, s *Store, question, want string) {
	t.Helper()
	var got string
	if err := s.db.QueryRow(question).Scan(&got); err != nil || got != want {
		t.Errorf("%s gives %q, %v; want %q", question, got, err, want)
	}
}

// has compares the names of the files of a folder.
func has(t *testing.T, dir string, want ...string) {
	t.Helper()
	have := contents(t, dir)
	for _, name := range want {
		if _, there := have[name]; !there {
			t.Errorf("%s is not there", name)
		}
		delete(have, name)
	}
	for name := range have {
		t.Errorf("%s is there", name)
	}
}

func TestAStoreMovesForward(t *testing.T) {
	dir := lived(t, first)
	s := enter(t, controller(first, second, third), dir)
	if s.Instance() != "lived" {
		t.Errorf("the store has the instance %q", s.Instance())
	}
	holds(t, s, "PRAGMA user_version", "3")
	holds(t, s, "SELECT note FROM host", "moved")
	holds(t, s, "SELECT count(*) FROM second, third", "0")
	update(t, s, func(tx *Tx) error { return rename(tx, "goes on") })
	closed(t, s)
	has(t, dir, File, LockFile, "before-form-3.db")
	if got := enter(t, controller(first, second, third), dir).Instance(); got != "goes on" {
		t.Errorf("the store has the instance %q once it is opened again", got)
	}
}

// TestAMoveIsWholeOrNothing fails after the first of two forms.
func TestAMoveIsWholeOrNothing(t *testing.T) {
	dir := lived(t, first)
	err := refused(t, controller(first, second, "INSERT INTO nowhere VALUES (1)"), dir)
	if !strings.Contains(err.Error(), "to form 3: form 3: ") || !strings.Contains(err.Error(), "nowhere") {
		t.Errorf("the refusal does not say which form fails, and why: %v", err)
	}
	has(t, dir, File, LockFile)
	former := enter(t, controller(first), dir)
	holds(t, former, "SELECT count(*) FROM pragma_table_info('host') WHERE name = 'note'", "0")
	update(t, former, func(tx *Tx) error { return rename(tx, "goes on") })
	closed(t, former)
	if got := enter(t, controller(first, second, third), dir).Instance(); got != "goes on" {
		t.Errorf("the store has the instance %q after the move that ended", got)
	}
}

// TestAMoveThatIsCutIsRunAgain kills a controller at each point of its move.
func TestAMoveThatIsCutIsRunAgain(t *testing.T) {
	for point, left := range map[string]string{
		"the copy is judged": "before-form-3.db.partial",
		"it begins":          "before-form-3.db",
		"it is half done":    "before-form-3.db",
		"it is not ended":    "before-form-3.db",
	} {
		t.Run(point, func(t *testing.T) {
			dir := lived(t, first)
			if said, err := child(t, "move", dir, point).CombinedOutput(); !killed(err) {
				t.Fatalf("the controller was not killed: %v\n%s", err, said)
			}
			if _, there := contents(t, dir)[left]; !there {
				t.Errorf("the controller left no %s", left)
			}
			former := enter(t, knows(door{mode: reads}, first), dir)
			if former.Instance() != "lived" {
				t.Errorf("the former version reads the instance %q", former.Instance())
			}
			closed(t, former)
			s := enter(t, controller(first, second, third), dir)
			if s.Instance() != "lived" {
				t.Errorf("the store has the instance %q", s.Instance())
			}
			holds(t, s, "SELECT note FROM host", "moved")
			closed(t, s)
			has(t, dir, File, LockFile, "before-form-3.db")
		})
	}
}

// remade has two tables, and again makes the one that the other points at.
const (
	pointing = `
CREATE TABLE sets (id INTEGER PRIMARY KEY, name TEXT NOT NULL) STRICT;
CREATE TABLE members (id INTEGER PRIMARY KEY, scale_set INTEGER REFERENCES sets (id) ON DELETE SET NULL) STRICT;
INSERT INTO sets VALUES (7, 'seven');
INSERT INTO members VALUES (1, 7);`
	remade = `
CREATE TABLE sets_again (id INTEGER PRIMARY KEY, name TEXT NOT NULL, note TEXT NOT NULL DEFAULT '') STRICT;
INSERT INTO sets_again (id, name) SELECT id, name FROM sets;
DROP TABLE sets;
ALTER TABLE sets_again RENAME TO sets;`
)

func TestAMoveEmptiesNoReference(t *testing.T) {
	dir := lived(t, form1+pointing)
	s := enter(t, controller(form1+pointing, remade), dir)
	holds(t, s, "SELECT coalesce(scale_set, 'none') FROM members", "7")
	if _, err := s.db.Exec("INSERT INTO members VALUES (2, 8)"); err == nil {
		t.Error("after its move the store takes a row that points at nothing")
	}
}

// TestAMoveLeavesNoReferenceToNothing: with the keys off SQLite takes away a row
// at which another points, and says nothing.
func TestAMoveLeavesNoReferenceToNothing(t *testing.T) {
	dir := lived(t, form1+pointing)
	err := refused(t, controller(form1+pointing, "DELETE FROM sets;"), dir)
	if !strings.Contains(err.Error(), "a row of members that points at none of sets") {
		t.Errorf("the refusal does not say what points at nothing: %v", err)
	}
	holds(t, enter(t, controller(form1+pointing), dir), "SELECT count(*) FROM sets", "1")
}

func TestAMoveHasTheTimeThatItNeeds(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir := lived(t.T, first)
		atPoint(t.T, func(string) error { t.pass(2 * limit); return nil })
		holds(t.T, enter(t.T, controller(first, second), dir), "SELECT note FROM host", "moved")
	})
}

// TestOnlyTheControllerMovesAStore has a file with nothing beside it, so that a
// look at it leaves nothing either.
func TestOnlyTheControllerMovesAStore(t *testing.T) {
	for name, by := range map[string]door{
		"existing": {mode: writes, locks: true}, "beside": {mode: writes}, "read only": {mode: reads},
	} {
		t.Run(name, func(t *testing.T) {
			dir := lived(t, first)
			byHand(t, dir, "PRAGMA journal_mode = DELETE")
			before := contents(t, dir)
			wants(t, refused(t, knows(by, first, second), dir), ErrOlder)
			unchanged(t, dir, before)
		})
	}
}

// TestAStoreThatMovedOnIsLeft: a command of the former version that asks for no
// lock may be open while the next version moves the store.
func TestAStoreThatMovedOnIsLeft(t *testing.T) {
	dir := lived(t, first)
	beside, reader := enter(t, knows(door{mode: writes}, first), dir), enter(t, knows(door{mode: reads}, first), dir)
	s := enter(t, controller(first, second), dir)
	asked := false
	wants(t, beside.Update(t.Context(), func(tx *Tx) error { asked = true; return rename(tx, "of the former version") }), ErrNewer)
	wants(t, reader.View(t.Context(), func(*View) error { asked = true; return nil }), ErrNewer)
	if got := named(t, s); asked || got != "lived" {
		t.Errorf("asked: %t, and the store has %q", asked, got)
	}
}

// TestAMoveLosesNoChange: what a command beside the controller was told as done
// is in the store that moved, and in the copy. While that command has the store
// open its last change is only in the log.
func TestAMoveLosesNoChange(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir := lived(t.T, first)
		beside := enter(t.T, knows(door{mode: writes}, first), dir)
		update(t.T, beside, func(tx *Tx) error { return rename(tx, "in the log") })
		tried := false
		atPoint(t.T, func(point string) error {
			if point != "the copy is judged" || tried || !copies(dir) {
				return nil
			}
			tried = true
			short, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			wants(t.T, beside.Update(short, func(tx *Tx) error { return rename(tx, "after the copy") }), context.DeadlineExceeded)
			return nil
		})
		s := enter(t.T, controller(first, second), dir)
		if !tried || s.Instance() != "in the log" {
			t.Errorf("tried: %t, and the store has the instance %q", tried, s.Instance())
		}
		closed(t.T, beside)
		closed(t.T, s)
		goBack(t.T, dir, "before-form-2.db")
		if got := enter(t.T, controller(first), dir).Instance(); got != "in the log" {
			t.Errorf("the copy has the instance %q", got)
		}
	})
}

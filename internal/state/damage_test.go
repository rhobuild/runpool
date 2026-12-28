// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// pageSize is what SQLite gives to each page of a new file.
const pageSize = 4096

// written puts the bytes of a store in a folder of its own.
func written(t *testing.T, text []byte) string {
	t.Helper()
	return folder(t, map[string]string{File: string(text)})
}

// broken gives the bytes of a store with one page overwritten, from 1.
func broken(text string, page int) []byte {
	changed := []byte(text)
	copy(changed[(page-1)*pageSize:], slices.Repeat([]byte{0xff}, pageSize))
	return changed
}

// rootOf gives the page where a table of a store begins.
func rootOf(t *testing.T, dir, table string) (page int) {
	t.Helper()
	db, err := connect(filepath.Join(dir, File), reads)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRow("SELECT rootpage FROM sqlite_schema WHERE name = ?", table).Scan(&page); err != nil {
		t.Fatal(err)
	}
	return page
}

// TestADamagedStoreIsNotServed breaks each page of a store in its turn, and cuts
// its end. A command may open what is damaged elsewhere than it looks, and is told so
// when it asks. The controller never does, and leaves it as it was, as a command in its
// place leaves what it refuses. Whoever refuses it says what it is, in one line. The store
// has no log, which whoever may write would give it.
func TestADamagedStoreIsNotServed(t *testing.T) {
	made := t.TempDir()
	s := enter(t, Open, made)
	live(t, s)
	closed(t, s)
	byHand(t, made, "PRAGMA journal_mode = DELETE")
	sound := contents(t, made)[File]
	pages := len(sound) / pageSize
	damaged := map[string][]byte{"half of it": []byte(sound[:pages/2*pageSize])}
	for page := 2; page <= pages; page++ {
		damaged["page "+strconv.Itoa(page)] = broken(sound, page)
	}
	commands, named := 0, 0
	for name, text := range damaged {
		t.Run(name, func(t *testing.T) {
			for door, by := range openers {
				dir := written(t, text)
				s, err := by(t.Context(), dir)
				if err == nil {
					wants(t, s.Intact(t.Context()), ErrDamaged)
					closed(t, s)
					if commands++; door == "open" {
						t.Error("the controller serves it")
					}
					continue
				}
				wants(t, err, ErrDamaged)
				if strings.Contains(err.Error(), "\n") {
					t.Errorf("the refusal has several lines: %v", err)
				}
				if strings.Contains(err.Error(), " "+name+": ") {
					named++
				}
				if door == "open" || door == "existing" {
					unchanged(t, dir, map[string]string{File: string(text)})
				}
			}
		})
	}
	if commands == 0 {
		t.Error("no command opens a store with any damage, so nothing is left to read or to remove")
	}
	if named == 0 {
		t.Error("no refusal names the page that is damaged")
	}
}

// TestAnIndexThatLacksRowsIsFound empties the page of each index that has only a part
// of its table. Such a page is a sound one, and the store would answer without what is
// open, or let in a second of what may be there once.
func TestAnIndexThatLacksRowsIsFound(t *testing.T) {
	made := t.TempDir()
	s := enter(t, Open, made)
	live(t, s)
	closed(t, s)
	sound := contents(t, made)[File]
	db, err := connect(filepath.Join(made, File), reads)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT name, rootpage FROM sqlite_schema WHERE type = 'index' AND sql LIKE '% WHERE %'")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	tried := 0
	for rows.Next() {
		var name string
		var page int
		if err := rows.Scan(&name, &page); err != nil {
			t.Fatal(err)
		}
		tried++
		t.Run(name, func(t *testing.T) {
			text := []byte(sound)
			empty := text[(page-1)*pageSize : page*pageSize]
			clear(empty)
			empty[0], empty[5] = 0x0a, 0x10 // an index with no row, whose free room begins at the end
			err := refused(t, Open, written(t, text))
			wants(t, err, ErrDamaged)
			if !strings.Contains(err.Error(), name) {
				t.Errorf("the refusal does not name the index: %v", err)
			}
			// A command opens it, and would find less than there is, with no error.
			if err := enter(t, existing, written(t, text)).Intact(t.Context()); !errors.Is(err, ErrDamaged) || !strings.Contains(err.Error(), name) {
				t.Errorf("a command is told %v", err)
			}
		})
	}
	if err := rows.Err(); err != nil || tried == 0 {
		t.Errorf("%d indexes were tried, %v", tried, err)
	}
}

// TestAStoreWithNoBeginningIsNotTouched: its first page says whose it is.
func TestAStoreWithNoBeginningIsNotTouched(t *testing.T) {
	text := broken(contents(t, lived(t, form1))[File], 1)
	for _, by := range openers {
		dir := written(t, text)
		before := contents(t, dir)
		wants(t, refused(t, by, dir), ErrNotOurs)
		unchanged(t, dir, before)
	}
}

// TestADamagedBeginningHasItsName changes each byte of the header of the file, which
// is 100 bytes long. Some say nothing that matters, and nobody is given the bare
// words of SQLite for the others. What a file with no log answers is not the same.
func TestADamagedBeginningHasItsName(t *testing.T) {
	dir := lived(t, form1)
	for _, journal := range []string{"WAL", "DELETE"} {
		byHand(t, dir, "PRAGMA journal_mode = "+journal)
		sound := contents(t, dir)[File]
		for at := range 100 {
			text := []byte(sound)
			text[at] ^= 0xff
			for door, by := range map[string]opener{"open": Open, "read only": OpenReadOnly} {
				s, err := by(t.Context(), written(t, text))
				if err == nil {
					if door == "open" {
						if err := s.Update(t.Context(), func(tx *Tx) error { return rename(tx, "changed") }); err != nil {
							t.Errorf("%s, byte %d: the controller serves it, and its first change gives %v", journal, at, err)
						}
					}
					closed(t, s)
					continue
				}
				if !errors.Is(err, ErrDamaged) && !errors.Is(err, ErrNotOurs) && !errors.Is(err, ErrNewer) {
					t.Errorf("%s, byte %d, %s: %v", journal, at, door, err)
				}
			}
		}
	}
}

// TestAnIndexThatSQLiteCannotReadIsDamage: the store opens, and SQLite fails as it
// compares with its table an index whose definition was damaged.
func TestAnIndexThatSQLiteCannotReadIsDamage(t *testing.T) {
	dir := t.TempDir()
	byHand(t, dir, "PRAGMA journal_mode = DELETE;"+form1+"CREATE TABLE last (text TEXT) STRICT; CREATE INDEX last_text ON last (text COLLATE NOCASE);"+
		"INSERT INTO host (instance) VALUES ('lived'); PRAGMA user_version = 1; PRAGMA application_id = 0x52554E50")
	sound := contents(t, dir)[File]
	closed(t, enter(t, controller(form1), written(t, []byte(sound))))
	text := strings.Replace(sound, "last (text COLLATE NOCASE)", "last (text COLLATE NOCASF)", 1)
	wants(t, refused(t, controller(form1), written(t, []byte(text))), ErrDamaged)
}

// TestAStoreOfNoInstanceIsDamaged, though SQLite finds each of its pages sound, as
// in one that was written again from what was left of it.
func TestAStoreOfNoInstanceIsDamaged(t *testing.T) {
	ways := doors(form1)
	ways["the next version"] = controller(form1, second)
	for lost, by := range map[string]string{"its row": "DELETE FROM host", "its table": "DROP TABLE host"} {
		made := lived(t, form1)
		byHand(t, made, "PRAGMA journal_mode = DELETE; "+by)
		for name, by := range ways {
			t.Run(lost+"/"+name, func(t *testing.T) {
				dir := t.TempDir()
				copied(t, made, dir)
				before := contents(t, dir)
				err := refused(t, by, dir)
				wants(t, err, ErrDamaged)
				if !strings.Contains(err.Error(), "which instance") {
					t.Errorf("the refusal does not say what is lost: %v", err)
				}
				if name == "open" || name == "the next version" {
					unchanged(t, dir, before)
				}
			})
		}
	}
}

// TestARowThatPointsAtNoneIsDamage: a scale set whose target is gone would be in no
// list, and nobody would delete it at GitHub.
func TestARowThatPointsAtNoneIsDamage(t *testing.T) {
	made := t.TempDir()
	s := enter(t, Open, made)
	live(t, s)
	closed(t, s)
	for _, table := range []string{"targets", "scale_sets", "runners"} {
		dir := t.TempDir()
		copied(t, made, dir)
		byHand(t, dir, "DELETE FROM "+table)
		err := refused(t, Open, dir)
		wants(t, err, ErrDamaged)
		if !strings.Contains(err.Error(), "that points at none of "+table) {
			t.Errorf("the refusal does not say what is lost: %v", err)
		}
	}
}

// TestAStoreSaysWhetherAControllerWouldServeIt, by each door and while it is open, and also
// one whose first page asks for a later SQLite, which this one opens and never changes, and
// one with a page in the place of another, as a disk that mistook them leaves it. Once
// it is closed it says nothing, and leaves the folder to whoever has it.
func TestAStoreSaysWhetherAControllerWouldServeIt(t *testing.T) {
	made := t.TempDir()
	closed(t, enter(t, Open, made))
	sound := contents(t, made)[File]
	later := []byte(sound)
	later[18] = 3
	index, table := (rootOf(t, made, "scale_sets_wanted")-1)*pageSize, (rootOf(t, made, "targets")-1)*pageSize
	misplaced := []byte(sound) // It ends the check of SQLite itself, with an error of its own.
	copy(misplaced[table:table+pageSize], sound[index:])
	wants(t, refused(t, Open, written(t, later)), ErrDamaged)
	for name, by := range openers {
		t.Run(name, func(t *testing.T) {
			dir := written(t, []byte(sound))
			s := enter(t, by, dir)
			if err := s.Intact(t.Context()); err != nil {
				t.Errorf("a sound store is said to be %v", err)
			}
			closed(t, s)
			before := contents(t, dir)
			if err := s.Intact(t.Context()); err == nil {
				t.Error("a store that is closed is said to be sound")
			}
			unchanged(t, dir, before)
			if name != "open" {
				for _, bad := range [][]byte{later, misplaced} {
					wants(t, enter(t, by, written(t, bad)).Intact(t.Context()), ErrDamaged)
				}
			}
		})
	}
}

// losing makes a table with a row that lost its one value. Every page of it is read, and
// the fault is what SQLite says of the row.
const losing = "CREATE TABLE last (text TEXT) STRICT; INSERT INTO last VALUES (NULL); PRAGMA writable_schema = 1;" +
	"UPDATE sqlite_schema SET sql = 'CREATE TABLE last (text TEXT NOT NULL) STRICT' WHERE name = 'last'"

// TestADamagedStoreIsNotMoved: a move writes in the store, and its copy would have
// the damage too.
func TestADamagedStoreIsNotMoved(t *testing.T) {
	dir := lived(t, form1)
	byHand(t, dir, losing)
	before := contents(t, dir)[File]
	wants(t, refused(t, controller(form1, second), dir), ErrDamaged)
	after := contents(t, dir)
	if _, there := after["before-form-2.db"]; there || after[File] != before {
		t.Errorf("a copy is there: %t; the file is the same: %t", there, after[File] == before)
	}
}

// judged is a table that asks point for each of its rows as SQLite judges them.
const judged = `
CREATE TABLE judged (name TEXT NOT NULL, is_there INTEGER NOT NULL GENERATED ALWAYS AS (point(name)) VIRTUAL) STRICT;
INSERT INTO judged VALUES ('a row is judged'), ('and another');`

// judges gives both ways of who asks for the whole of a store: a start, and a command that
// has it open.
func judges(t *testing.T, dir string) map[string]func(ctx context.Context) error {
	return map[string]func(ctx context.Context) error{
		"a start": func(ctx context.Context) error {
			s, err := controller(form1+judged)(ctx, dir)
			if err == nil {
				err = s.Close()
			}
			return err
		},
		"a command": enter(t, doors(form1 + judged)["beside"], dir).Intact,
	}
}

func TestALargeStoreHasTheTimeThatItsPagesNeed(t *testing.T) {
	inBubble(t, func(t bubble) {
		for name, judge := range judges(t.T, lived(t.T, form1+judged)) {
			asked := false
			atPoint(t.T, func(string) error { asked = true; t.pass(2 * limit); return nil })
			if err := judge(t.Context()); err != nil || !asked {
				t.Errorf("%s gives %v, and its rows were judged: %v", name, err, asked)
			}
		}
	})
}

// TestWhoeverIsStoppedFindsNoDamage: the pages of a large store take long, and whoever
// stops meanwhile is not told to save what is sound.
func TestWhoeverIsStoppedFindsNoDamage(t *testing.T) {
	inBubble(t, func(t bubble) {
		for name, judge := range judges(t.T, lived(t.T, form1+judged)) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			atPoint(t.T, func(string) error { stop(); t.pass(limit); return nil })
			if err := judge(ctx); !errors.Is(err, context.Canceled) || errors.Is(err, ErrDamaged) {
				t.Errorf("%s that was stopped ends with %v", name, err)
			}
		}
	})
}

// TestAStoreIsJudgedWithItsLog: a kill leaves in the log pages that are newer than
// those of the file, which nobody reads any more.
func TestAStoreIsJudgedWithItsLog(t *testing.T) {
	dir := lived(t, form1)
	update(t, enter(t, controller(form1), dir), func(tx *Tx) error { return rename(tx, "in the log") })
	killed := contents(t, dir)
	killed[File] = string(broken(killed[File], rootOf(t, dir, "host")))
	if got := enter(t, controller(form1), folder(t, killed)).Instance(); got != "in the log" {
		t.Errorf("the store has the instance %q", got)
	}
}

// TestADamagedStoreIsRemoved: whoever gives it up needs no repair first.
func TestADamagedStoreIsRemoved(t *testing.T) {
	dir := lived(t, form1+pointing)
	byHand(t, dir, "PRAGMA journal_mode = DELETE")
	sound := contents(t, dir)[File]
	if err := os.WriteFile(filepath.Join(dir, File), broken(sound, len(sound)/pageSize), 0o600); err != nil {
		t.Fatal(err)
	}
	wants(t, refused(t, controller(form1+pointing), dir), ErrDamaged)
	if err := enter(t, doors(form1 + pointing)["existing"], dir).Remove(t.Context()); err != nil {
		t.Fatal(err)
	}
	has(t, dir, LockFile)
}

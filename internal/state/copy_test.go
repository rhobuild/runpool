// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// goBack does what the refusal of a newer store says.
func goBack(t *testing.T, dir, copy string) {
	t.Helper()
	if err := forget(filepath.Join(dir, File), filepath.Join(dir, File+"-wal"), filepath.Join(dir, File+"-shm")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, copy), filepath.Join(dir, File)); err != nil {
		t.Fatal(err)
	}
}

// TestACopyGivesTheFormerStoreBack leaves the store open in the newer version, so
// that the files of a crash are beside it.
func TestACopyGivesTheFormerStoreBack(t *testing.T) {
	dir := lived(t, form1)
	newer := enter(t, knows(door{mode: makes}, form1, second), dir)
	update(t, newer, func(tx *Tx) error { return rename(tx, "of the newer version") })
	for name, by := range doors(form1) {
		err := refused(t, by, dir)
		wants(t, err, ErrNewer)
		if !strings.Contains(err.Error(), "delete state.db, state.db-wal and state.db-shm, and rename before-form-2.db to state.db") {
			t.Errorf("%s: the refusal does not say how to go back: %v", name, err)
		}
	}
	goBack(t, dir, "before-form-2.db")
	s := enter(t, controller(form1), dir)
	if s.Instance() != "lived" {
		t.Errorf("the former version has the instance %q", s.Instance())
	}
	update(t, s, func(tx *Tx) error { return rename(tx, "goes on") })
	closed(t, s)
	has(t, dir, File, LockFile)
}

// TestOnlyACopyThatHelpsIsNamed: one that this version cannot open either is no
// way back, and what somebody else gave that name is none.
func TestOnlyACopyThatHelpsIsNamed(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, dir string){
		"a copy of a form between": func(*testing.T, string) {},
		"a copy that is gone": func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "before-form-3.db")); err != nil {
				t.Fatal(err)
			}
		},
		"a file of somebody": func(t *testing.T, dir string) {
			other := t.TempDir()
			byHand(t, other, "PRAGMA journal_mode = DELETE; CREATE TABLE notes (text TEXT)")
			if err := os.Rename(filepath.Join(other, File), filepath.Join(dir, "before-form-3.db")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := lived(t, form1, second)
			closed(t, enter(t, controller(form1, second, third), dir))
			change(t, dir)
			if err := refused(t, controller(form1), dir); strings.Contains(err.Error(), "before-form") {
				t.Errorf("the refusal names it: %v", err)
			}
		})
	}
}

// TestACopyIsSoundBeforeItHasItsName breaks the store by hand, and the version
// that comes next leaves it as it is.
func TestACopyIsSoundBeforeItHasItsName(t *testing.T) {
	for name, broken := range map[string]func(*testing.T, string){
		"a value that was lost": func(t *testing.T, dir string) {
			byHand(t, dir, "CREATE TABLE last (text TEXT) STRICT; INSERT INTO last VALUES (NULL); PRAGMA writable_schema = 1;"+
				"UPDATE sqlite_schema SET sql = 'CREATE TABLE last (text TEXT NOT NULL) STRICT' WHERE name = 'last'")
		},
		"a page that was lost": func(t *testing.T, dir string) {
			byHand(t, dir, "CREATE TABLE last (text TEXT) STRICT; INSERT INTO last VALUES ('lost'); PRAGMA journal_mode = DELETE")
			path := filepath.Join(dir, File)
			text := []byte(contents(t, dir)[File])
			copy(text[len(text)-4096:], slices.Repeat([]byte{0xff}, 4096))
			if err := os.WriteFile(path, text, 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := lived(t, form1)
			broken(t, dir)
			if err := os.WriteFile(filepath.Join(dir, "before-form-2.db"), []byte("of a former try"), 0o600); err != nil {
				t.Fatal(err)
			}
			err := refused(t, controller(form1, second), dir)
			if !strings.Contains(err.Error(), "copy it first: ") {
				t.Errorf("the refusal is not of the copy: %v", err)
			}
			has(t, dir, File, LockFile, "before-form-2.db")
			if got := contents(t, dir)["before-form-2.db"]; got != "of a former try" {
				t.Errorf("the copy of the former try has %.40q", got)
			}
			holds(t, enter(t, knows(door{mode: reads}, form1), dir), "PRAGMA user_version", "1")
		})
	}
}

func TestWhatIsNoCopyIsRefused(t *testing.T) {
	dir := lived(t, form1)
	path := filepath.Join(dir, File)
	if err := sound(t.Context(), path, 1); err != nil {
		t.Fatalf("a sound one is refused: %v", err)
	}
	if err := sound(t.Context(), path, 2); err == nil {
		t.Error("one of another form is taken")
	}
	byHand(t, dir, "PRAGMA application_id = 7")
	if err := sound(t.Context(), path, 1); err == nil {
		t.Error("one with another mark is taken")
	}
}

// TestASecondTryCopiesAgain: the first one is cut when it has its copy. Until the
// next the former version serves, and what it wrote is in the copy of the second.
// The next version moves that copy too, once it has the name of the store.
func TestASecondTryCopiesAgain(t *testing.T) {
	dir := lived(t, first)
	if err := keep(t.Context(), filepath.Join(dir, File), 1, 2); err != nil {
		t.Fatal(err)
	}
	former := enter(t, controller(first), dir)
	update(t, former, func(tx *Tx) error { return rename(tx, "a week later") })
	closed(t, former)
	closed(t, enter(t, controller(first, second), dir))
	goBack(t, dir, "before-form-2.db")
	s := enter(t, controller(first, second), dir)
	if s.Instance() != "a week later" {
		t.Errorf("the copy has the instance %q", s.Instance())
	}
	holds(t, s, "SELECT note FROM host", "moved")
}

// TestWhatACutLeftIsNoCopy has what a controller leaves when it is killed while
// it writes the copy.
func TestWhatACutLeftIsNoCopy(t *testing.T) {
	for name, by := range map[string]opener{"the former version": controller(first), "the next one": controller(first, second)} {
		t.Run(name, func(t *testing.T) {
			dir := lived(t, first)
			want := []string{File, LockFile}
			if name == "the next one" {
				want = append(want, "before-form-2.db")
			}
			for _, name := range []string{"before-form-2.db.partial", "before-form-2.db.partial-journal"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte("half a copy"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			closed(t, enter(t, by, dir))
			has(t, dir, want...)
		})
	}
}

// TestOneCopyStays: with nothing to move, too. A copy of a version that knows
// more is not judged, and neither is a file that only looks like one.
func TestOneCopyStays(t *testing.T) {
	dir := lived(t, first)
	closed(t, enter(t, controller(first, second), dir))
	closed(t, enter(t, controller(first, second, third), dir))
	has(t, dir, File, LockFile, "before-form-3.db")
	for _, name := range []string{"before-form-2.db", "before-form-4.db", "before-form-2.db.mine", "my-before-form-2.db"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	closed(t, enter(t, controller(first, second, third), dir))
	has(t, dir, File, LockFile, "before-form-3.db", "before-form-4.db", "before-form-2.db.mine", "my-before-form-2.db")
}

// TestACopyIsOnTheDiskBeforeTheStoreMoves: after a power cut a store that moved
// has its copy, whole and with its name.
func TestACopyIsOnTheDiskBeforeTheStoreMoves(t *testing.T) {
	dir := lived(t, form1)
	var seen []string
	onDisk(t, func(path string) error {
		seen = append(seen, path)
		_, named := contents(t, dir)["before-form-2.db"]
		if named != (path == dir) {
			t.Errorf("%s: the copy has its name: %t", path, named)
		}
		_, form, _, err := numbers(t.Context(), filepath.Join(dir, File), reads)
		if form != 1 {
			t.Errorf("%s: the store has form %d already", path, form)
		}
		return err
	})
	closed(t, enter(t, controller(form1, second), dir))
	if want := []string{filepath.Join(dir, "before-form-2.db.partial"), dir}; !slices.Equal(seen, want) {
		t.Errorf("the disk was asked for %v; want %v", seen, want)
	}
}

// onDisk asks a test before each wait for the disk, which fails as the test says.
func onDisk(t *testing.T, ask func(path string) error) {
	t.Helper()
	wait := toDisk
	toDisk = func(path string) error {
		if err := ask(path); err != nil {
			return err
		}
		return wait(path)
	}
	t.Cleanup(func() { toDisk = wait })
}

// TestACopyStaysInItsFolder: SQLite reads a relative path that begins with file:
// as an address.
func TestACopyStaysInItsFolder(t *testing.T) {
	t.Chdir(t.TempDir())
	const dir = "file:state?mode=memory"
	mkdir(t, ".", dir)
	closed(t, enter(t, controller(first), dir))
	closed(t, enter(t, controller(first, second), dir))
	has(t, dir, File, LockFile, "before-form-2.db")
}

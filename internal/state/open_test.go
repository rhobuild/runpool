// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/migration"
)

func TestAStoreKeepsItsInstance(t *testing.T) {
	dir := t.TempDir()
	s := enter(t, Open, dir)
	instance := s.Instance()
	closed(t, s)
	if !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(instance) {
		t.Errorf("the instance is %q; want 8 hexadecimal digits", instance)
	}
	for name, by := range openers {
		s := enter(t, by, dir)
		if got := s.Instance(); got != instance {
			t.Errorf("%s: the instance is %q; it was %q", name, got, instance)
		}
		closed(t, s)
	}
	if other := enter(t, Open, t.TempDir()).Instance(); other == instance {
		t.Errorf("two stores are both %s", other)
	}
}

func TestNoDoorOpensAVolumeOfVersionOne(t *testing.T) {
	for name, by := range openers {
		t.Run(name, func(t *testing.T) {
			dir := folder(t, map[string]string{migration.StateFileV1: "what 1.x wrote"})
			before := contents(t, dir)
			if r := (*migration.RequiredError)(nil); !errors.As(refused(t, by, dir), &r) || !removesTheVolume(r) {
				t.Errorf("the refusal is %+v; want the one of a volume that 1.x alone used", r)
			}
			if after := contents(t, dir); !maps.Equal(before, after) {
				t.Errorf("the folder has %v; it had %v", after, before)
			}
		})
	}
}

// TestTheRefusalOfVersionOneKnowsThisStore holds the name of the file to the
// one that migration looks for. With another, the steps that the operator gets
// would remove the volume, and the store with it.
func TestTheRefusalOfVersionOneKnowsThisStore(t *testing.T) {
	dir := folder(t, map[string]string{migration.StateFileV1: "what 1.x wrote"})
	made := t.TempDir()
	closed(t, enter(t, Open, made))
	copied(t, made, dir)
	for name, by := range openers {
		if r := (*migration.RequiredError)(nil); !errors.As(refused(t, by, dir), &r) || removesTheVolume(r) {
			t.Errorf("%s: the refusal is %+v; want one that knows of the store beside", name, r)
		}
	}
}

// removesTheVolume says whether the steps of a refusal end the volume, which is
// right only when no store of this version is in it.
func removesTheVolume(r *migration.RequiredError) bool {
	return strings.Contains(r.Error(), "docker volume rm")
}

func TestOnlyOneDoorMakesAStore(t *testing.T) {
	for name, by := range openers {
		if name == "open" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			wants(t, refused(t, by, dir), ErrNoState)
			wants(t, refused(t, by, filepath.Join(dir, "none")), ErrNoState)
			if files := contents(t, dir); len(files) > 0 {
				t.Errorf("it left %v in an empty folder", slices.Collect(maps.Keys(files)))
			}
		})
	}
}

func TestAForeignFileIsNotTouched(t *testing.T) {
	for kind, make := range map[string]func(*testing.T) string{
		// To connect for writing would change its journal, and so its bytes.
		"another database": func(t *testing.T) string {
			dir := t.TempDir()
			byHand(t, dir, "PRAGMA journal_mode = DELETE; CREATE TABLE notes (text TEXT)")
			return dir
		},
		"the form of another program": func(t *testing.T) string {
			dir := t.TempDir()
			byHand(t, dir, "PRAGMA user_version = 1; CREATE TABLE notes (text TEXT)")
			return dir
		},
		"an empty database with a mark": func(t *testing.T) string {
			dir := t.TempDir()
			byHand(t, dir, "PRAGMA application_id = 7")
			return dir
		},
		"our mark with no form": func(t *testing.T) string {
			dir := t.TempDir()
			byHand(t, dir, "PRAGMA application_id = 0x52554E50")
			return dir
		},
		"no database": func(t *testing.T) string {
			return folder(t, map[string]string{File: strings.Repeat("a text of somebody\n", 100)})
		},
		// Its owner has a change to undo, and it is not for us to do it.
		"a database that was cut": func(t *testing.T) string {
			dir := t.TempDir()
			byHand(t, dir, "PRAGMA journal_mode = DELETE; CREATE TABLE notes (text TEXT)")
			cutAtItsBirth(t, dir)
			return dir
		},
	} {
		for name, by := range openers {
			t.Run(kind+"/"+name, func(t *testing.T) {
				dir := make(t)
				before := contents(t, dir)
				wants(t, refused(t, by, dir), ErrNotOurs)
				unchanged(t, dir, before)
			})
		}
	}
}

func TestANewerFormIsRefused(t *testing.T) {
	for name, by := range openers {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			closed(t, enter(t, Open, dir))
			byHand(t, dir, "PRAGMA user_version = 7041; PRAGMA journal_mode = DELETE")
			before := contents(t, dir)
			err := refused(t, by, dir)
			wants(t, err, ErrNewer)
			if !strings.Contains(err.Error(), "7041") {
				t.Errorf("the refusal does not say which form it found: %v", err)
			}
			unchanged(t, dir, before)
		})
	}
}

// unchanged holds a folder to what it had. The file of the lock may be new.
func unchanged(t *testing.T, dir string, before map[string]string) {
	t.Helper()
	after := contents(t, dir)
	delete(before, LockFile)
	delete(after, LockFile)
	if !maps.Equal(before, after) {
		t.Errorf("the files of the folder changed, or there are others: %v, and before %v",
			slices.Sorted(maps.Keys(after)), slices.Sorted(maps.Keys(before)))
	}
}

// TestAStoreHalfMadeBeginsAgain cuts the first start after its first table.
func TestAStoreHalfMadeBeginsAgain(t *testing.T) {
	dir := t.TempDir()
	cut := []string{forms()[0] + "\nCREATE TABLE host (id INTEGER);"}
	if s, err := open(t.Context(), dir, door{mode: makes, locks: true}, cut); err == nil {
		s.Close()
		t.Fatal("a store was made of a form that fails")
	}
	if _, there := contents(t, dir)[File]; !there {
		t.Fatal("the first start left no file, so nothing was cut")
	}
	for name, by := range openers {
		if name != "open" {
			wants(t, refused(t, by, dir), ErrNoState)
		}
	}
	if instance := enter(t, Open, dir).Instance(); instance == "" {
		t.Error("the store has no instance")
	}
}

// cutAtItsBirth leaves beside a file the journal of a change that made it from
// nothing, as a program that ends before it can delete that journal does. It is
// the header of https://sqlite.org/fileformat.html#the_rollback_journal: no page
// to put back, a file that had none, sectors of 512 bytes and pages of 4096.
func cutAtItsBirth(t *testing.T, dir string) {
	t.Helper()
	journal := make([]byte, 512)
	copy(journal, "\xd9\xd5\x05\xf9\x20\xa1\x63\xd7"+"\x00\x00\x00\x00"+"once"+"\x00\x00\x00\x00"+"\x00\x00\x02\x00"+"\x00\x00\x10\x00")
	if err := os.WriteFile(filepath.Join(dir, File+"-journal"), journal, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestAFileHalfMadeBeginsAgain cuts the first start while SQLite sets the
// journal of the file, which is before the first table and most of that start.
func TestAFileHalfMadeBeginsAgain(t *testing.T) {
	for name, by := range openers {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			byHand(t, dir, "PRAGMA journal_mode = WAL")
			cutAtItsBirth(t, dir)
			if name != "open" {
				wants(t, refused(t, by, dir), ErrNoState)
				return
			}
			instance := enter(t, by, dir).Instance()
			if got := enter(t, OpenReadOnly, dir).Instance(); got != instance {
				t.Errorf("the store is %q, and was made as %q", got, instance)
			}
		})
	}
}

// TestALinkIsNoStore: a store behind a link is in a folder that another
// controller may hold.
func TestALinkIsNoStore(t *testing.T) {
	made := t.TempDir()
	closed(t, enter(t, Open, made))
	for name, by := range openers {
		dir := t.TempDir()
		if err := os.Symlink(filepath.Join(made, File), filepath.Join(dir, File)); err != nil {
			t.Fatal(err)
		}
		t.Run(name, func(t *testing.T) { wants(t, refused(t, by, dir), ErrNotOurs) })
	}
}

// TestADoorThatWritesGivesAStoreThatTakesChanges: SQLite opens a file that it
// may not write for reading, and those that a kill leaves beside it too. Root may write any file, so there it is opened, and
// then the change has to work.
func TestADoorThatWritesGivesAStoreThatTakesChanges(t *testing.T) {
	made := t.TempDir()
	enter(t, Open, made)
	killed := contents(t, made)
	for name, by := range openers {
		for kind, may := range map[string]struct {
			of   string
			mode os.FileMode
		}{
			"the file": {File, 0o400}, "the log": {File + "-wal", 0o400}, "the index of the log": {File + "-shm", 0o400}, "the folder": {".", 0o500},
			"the file, nor read": {File, 0}, "the log, nor read": {File + "-wal", 0}, "the index, nor read": {File + "-shm", 0},
		} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				dir := folder(t, killed)
				if err := os.Chmod(filepath.Join(dir, may.of), may.mode); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Chmod(dir, 0o700) }) //nolint:errcheck // the folder of the test goes, or its removal says why not
				s, err := by(t.Context(), dir)
				if err != nil {
					wants(t, err, fs.ErrPermission)
					if may.of != "." && !strings.Contains(err.Error(), ": "+may.of+" may not be ") {
						t.Errorf("the refusal does not say which file it is: %v", err)
					}
					return
				}
				defer s.Close()
				if err := s.Update(t.Context(), func(tx *Tx) error { return rename(tx, "changed") }); err != nil && name != "read only" {
					t.Errorf("it was opened, and its first change gives %v", err)
				}
			})
		}
	}
}

func TestAnyFolderHoldsAStore(t *testing.T) {
	for name, folder := range map[string]string{
		"a space":           "my state",
		"a question":        "state?mode=memory",
		"a number sign":     "state#1",
		"a percent":         "state%41",
		"a letter of two":   "año",
		"a server's name":   "localhost",
		"a folder above it": "../state",
	} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			t.Chdir(mkdir(t, base, "here"))
			dir := mkdir(t, base, filepath.Join("here", folder))
			instance := ""
			for _, way := range []string{folder, dir} { // from here, and from the root
				s := enter(t, Open, way)
				if instance != "" && s.Instance() != instance {
					t.Errorf("%s has another store than %s", way, folder)
				}
				instance = s.Instance()
				closed(t, s)
			}
			if _, there := contents(t, dir)[File]; !there {
				t.Errorf("the store of %s is not in it", dir)
			}
		})
	}
}

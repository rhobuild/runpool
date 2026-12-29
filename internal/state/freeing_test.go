// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"database/sql/driver"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/rhobuild/runpool/v2/internal/migration"
	"github.com/rhobuild/runpool/v2/internal/state/internal/seam"
)

// crowded is a small disk that has room for bytes, and for not one file more.
func crowded(t *testing.T) disk {
	on := small(t)
	others := mkdir(t, filepath.Dir(on.folder), "files")
	on.fill = func(t *testing.T) {
		for n := 0; ; n++ {
			file, err := os.Create(filepath.Join(others, strconv.Itoa(n)))
			if errors.Is(err, syscall.ENOSPC) {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			file.Close()
		}
	}
	on.free = func(t *testing.T) {
		if err := errors.Join(os.RemoveAll(others), os.Mkdir(others, 0o700), toDisk(others)); err != nil {
			t.Fatal(err)
		}
	}
	return on
}

func onEachDisk(t *testing.T, body func(t *testing.T, on disk)) {
	t.Run("a limit of the system", func(t *testing.T) {
		if inOneProcess(t) {
			body(t, limited(t))
		}
	})
	if *smallDisk != "" {
		t.Run("a small disk", func(t *testing.T) { body(t, small(t)) })
		t.Run("a small disk with no file more", func(t *testing.T) { body(t, crowded(t)) })
	}
}

// left puts in a folder a store as the last controller left it: closed in order, or
// killed with its last change in the log alone.
func left(t *testing.T, dir string, killed bool) (instance string) {
	t.Helper()
	made := t.TempDir()
	s := enter(t, controller(counted), made)
	if err := s.Update(t.Context(), func(tx *Tx) error { return count(tx, theController, 1) }); err != nil {
		t.Fatal(err)
	}
	if !killed {
		closed(t, s)
	}
	if log := contents(t, made)[File+"-wal"]; killed == (log == "") {
		t.Fatalf("it was killed: %v, and its log has %d bytes", killed, len(log))
	}
	asKilled(t, made, dir)
	return s.Instance()
}

// asKilled puts in a folder what a kill at this moment leaves in another one. The index of
// the log is left out, since SQLite makes it again, and the room of a former one may be
// enough for that.
func asKilled(t *testing.T, from, to string) {
	t.Helper()
	files := contents(t, from)
	delete(files, File+"-shm")
	for name, text := range files {
		replace(t, to, name, text)
	}
}

func TestAStartOnAFullDiskAsksForRoomOnce(t *testing.T) {
	onEachDisk(t, func(t *testing.T, on disk) {
		for _, killed := range []bool{false, true} {
			instance := left(t, on.folder, killed)
			on.fill(t)
			asked := 0
			s := enter(t, place{frees: func(of string) {
				if asked++; of != instance {
					t.Errorf("room is asked for the instance %q; want %q", of, instance)
				}
				// Whoever made room with the folder free could take away what a controller that
				// came in between is making.
				for _, by := range []opener{Open, existing} {
					wants(t, refused(t, by, on.folder), ErrLocked)
				}
				on.free(t)
			}}.opens(on), on.folder)
			if asked != 1 {
				t.Errorf("room was asked for %d times", asked)
			}
			if got := counts(t, s)[theController]; got != 1 || s.Instance() != instance {
				t.Errorf("the store is of %s and has %d changes; want 1 of %s", s.Instance(), got, instance)
			}
			closed(t, s)
		}
	})
}

func TestADiskThatStaysFullIsSaid(t *testing.T) {
	onEachDisk(t, func(t *testing.T, on disk) {
		instance := left(t, on.folder, true)
		on.fill(t)
		asked := 0
		err := refused(t, place{frees: func(string) { asked++ }}.opens(on), on.folder)
		// Whoever only looks needs those files too, and asks nobody for room.
		wants(t, refused(t, knows(door{mode: reads}, counted), on.folder), ErrDiskFull)
		on.free(t)
		wants(t, err, ErrDiskFull)
		if asked != 1 || strings.Contains(err.Error(), "\n") {
			t.Errorf("room was asked for %d times, and the refusal is %v", asked, err)
		}
		s := enter(t, place{frees: nothing(t)}.opens(on), on.folder)
		if s.Instance() != instance {
			t.Errorf("with room again the store is of %q; want %q", s.Instance(), instance)
		}
		closed(t, s)
	})
}

// TestAStoreThatStaysClosedWithRoomSaysWhy: the second try has reasons of its own.
func TestAStoreThatStaysClosedWithRoomSaysWhy(t *testing.T) {
	onEachDisk(t, func(t *testing.T, on disk) {
		left(t, on.folder, false)
		bad := misread(t, contents(t, on.folder)[File])
		on.fill(t)
		wants(t, refused(t, place{frees: func(string) {
			on.free(t)
			replace(t, on.folder, File, bad)
		}}.opens(on), on.folder), ErrDamaged)
	})
}

// misread damages a rule in the definition of a table, which SQLite reads only in a store
// that it may write. A page may still have the text that moved away from it, so each copy is
// damaged.
func misread(t *testing.T, sound string) string {
	t.Helper()
	bad := strings.ReplaceAll(sound, "CHECK (instance <> '')", "CHECK (instancf <> '')")
	if bad == sound {
		t.Fatal("no table has such a rule")
	}
	return bad
}

// TestTheFirstStartOnAFullDiskFreesNothing: it has no instance, so nothing on the machine
// is known to be its own.
func TestTheFirstStartOnAFullDiskFreesNothing(t *testing.T) {
	onEachDisk(t, func(t *testing.T, on disk) {
		on.fill(t)
		wants(t, refused(t, place{frees: nothing(t)}.opens(on), on.folder), ErrDiskFull)
		on.free(t)
		if instance := enter(t, place{frees: nothing(t)}.opens(on), on.folder).Instance(); instance == "" {
			t.Error("the store has no instance")
		}
	})
}

// TestRoomIsAskedForNoOtherFailure, on a disk with room and on one with none: what keeps
// each of these stores closed is there after any room was made.
func TestRoomIsAskedForNoOtherFailure(t *testing.T) {
	others := map[string]struct {
		make func(t *testing.T, dir string)
		want error
		late bool // SQLite needs room to find it, so a full disk is said too
	}{
		"a store of a newer version": {func(t *testing.T, dir string) {
			left(t, dir, false)
			byHand(t, dir, "PRAGMA user_version = 7041")
		}, ErrNewer, true},
		"a store whose newer version is in its log": {func(t *testing.T, dir string) {
			made := t.TempDir()
			left(t, made, false)
			db, err := connect(filepath.Join(made, File), writes)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec("PRAGMA user_version = 7041"); err != nil {
				t.Fatal(err)
			}
			asKilled(t, made, dir)
		}, ErrNewer, true},
		"a store that is damaged": {func(t *testing.T, dir string) {
			left(t, dir, false)
			replace(t, dir, File, string(broken(contents(t, dir)[File], rootOf(t, dir, "host"))))
		}, ErrDamaged, true},
		"a store with damage that no start reads": {func(t *testing.T, dir string) {
			left(t, dir, false)
			replace(t, dir, File, string(broken(contents(t, dir)[File], rootOf(t, dir, "changes"))))
		}, ErrDamaged, true},
		"a store with damage that its log does not cure": {func(t *testing.T, dir string) {
			same := t.TempDir() // It has the same pages, and no index beside it is left here.
			left(t, same, false)
			left(t, dir, true)
			replace(t, dir, File, string(broken(contents(t, dir)[File], rootOf(t, same, "loops"))))
		}, ErrDamaged, true},
		"a store whose table says a rule that SQLite cannot read": {func(t *testing.T, dir string) {
			left(t, dir, false)
			replace(t, dir, File, misread(t, contents(t, dir)[File]))
		}, ErrDamaged, true},
		"a store whose first page asks for a later SQLite to write": {func(t *testing.T, dir string) {
			left(t, dir, false)
			text := []byte(contents(t, dir)[File])
			text[18] = 3
			replace(t, dir, File, string(text))
		}, ErrDamaged, true},
		"a file of somebody else": {func(t *testing.T, dir string) {
			replace(t, dir, File, strings.Repeat("a text of somebody\n", 100))
		}, ErrNotOurs, false},
		"the log of a store that is gone": {func(t *testing.T, dir string) {
			left(t, dir, true)
			if err := os.Remove(filepath.Join(dir, File)); err != nil {
				t.Fatal(err)
			}
		}, ErrOnlyLog, false},
		"a store whose log may not be written": {func(t *testing.T, dir string) {
			if os.Getuid() == 0 {
				t.Skip("root writes every file")
			}
			left(t, dir, true)
			if err := os.Chmod(filepath.Join(dir, File+"-wal"), 0o400); err != nil {
				t.Fatal(err)
			}
		}, os.ErrPermission, true},
		"a folder that another controller has": {func(t *testing.T, dir string) {
			left(t, dir, false)
			lock, err := hold(dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { release(lock) }) //nolint:errcheck // the test ends, and its files with it
		}, ErrLocked, false},
	}
	judge := func(t *testing.T, on disk, fill bool) {
		for name, other := range others {
			t.Run(name, func(t *testing.T) {
				on := on
				on.folder = t.TempDir()
				other.make(t, on.folder)
				if fill {
					on.fill(t)
					defer on.free(t)
				}
				err := refused(t, place{frees: nothing(t)}.opens(on), on.folder)
				wants(t, err, other.want)
				if errors.Is(err, ErrDiskFull) != (fill && other.late) {
					t.Errorf("the disk is full: %v, and the refusal is %v", fill, err)
				}
			})
		}
	}
	t.Run("with room", func(t *testing.T) { judge(t, disk{}, false) })
	t.Run("with none", func(t *testing.T) {
		if inOneProcess(t) {
			judge(t, limited(t), true)
		}
	})
	t.Run("a volume of version 1", func(t *testing.T) {
		dir := folder(t, map[string]string{migration.StateFileV1: "what 1.x wrote"})
		if r := (*migration.RequiredError)(nil); !errors.As(refused(t, place{frees: nothing(t)}.opens(disk{}), dir), &r) {
			t.Error("it is not refused for what it is")
		}
	})
	// With a log beside the store, SQLite says of it what it says of a disk with no room.
	t.Run("a folder that may not be written", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root writes in every folder")
		}
		for _, killed := range []bool{false, true} {
			dir := t.TempDir()
			left(t, dir, killed)
			if err := os.Chmod(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			err := refused(t, place{frees: nothing(t)}.opens(disk{}), dir)
			if !errors.Is(err, os.ErrPermission) || errors.Is(err, ErrDiskFull) {
				t.Errorf("a controller was killed there: %v, and the refusal is %v", killed, err)
			}
			if err := os.Chmod(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// elsewhere is SQLite that cannot open its files for a reason that is not of this folder.
type elsewhere struct{ driver.Connector }

func (elsewhere) Connect(ctx context.Context) (driver.Conn, error) {
	other, err := sqlite.NewConnector("file:/no/such/folder/of/a/store?mode=ro")
	if err != nil {
		return nil, err
	}
	return other.Connect(ctx)
}

// TestTheDiskSaysWhetherItIsFull of a sound store that SQLite cannot open. What SQLite
// says is what it says of a file for which a disk has no room.
func TestTheDiskSaysWhetherItIsFull(t *testing.T) {
	dir := t.TempDir()
	left(t, dir, false)
	for name, c := range map[string]struct {
		says error
		full bool
	}{
		"it has room":                 {nil, false},
		"it has none":                 {syscall.ENOSPC, true},
		"its owner has none":          {syscall.EDQUOT, true},
		"it fails":                    {syscall.EIO, false},
		"its folder takes no new one": {syscall.EACCES, false},
	} {
		t.Run(name, func(t *testing.T) {
			asked := 0
			by := door{mode: makes, locks: true, on: place{frees: func(string) { asked++ }},
				between: seam.Put(func(sqlite driver.Connector) driver.Connector { return elsewhere{sqlite} }),
				asks: func(of string) error {
					if of != dir {
						t.Errorf("the disk of %s is asked; want that of %s", of, dir)
					}
					return c.says
				}}
			err := refused(t, knows(by, counted), dir)
			if code(err)&0xff != sqlite3.SQLITE_CANTOPEN || errors.Is(err, ErrDiskFull) != c.full || (asked == 1) != c.full {
				t.Errorf("room was asked for %d times, and the refusal is %v", asked, err)
			}
			// A command beside the controller writes nothing to find out.
			by.locks, by.asks = false, func(string) error { t.Error("a command asked the disk"); return nil }
			for _, by.mode = range []string{reads, writes} {
				if err := refused(t, knows(by, counted), dir); errors.Is(err, ErrDiskFull) {
					t.Errorf("a command is refused with %v", err)
				}
			}
		})
	}
}

// TestAMoveOnAFullDiskAsksForRoom: a move writes a copy of the whole store, so it finds a
// disk full on which SQLite opened the store. A command that reads has made what that takes.
func TestAMoveOnAFullDiskAsksForRoom(t *testing.T) {
	onEachDisk(t, func(t *testing.T, on disk) {
		s := enter(t, controller(first), on.folder)
		update(t, s, func(tx *Tx) error { return rename(tx, "lived") })
		closed(t, s)
		reader := enter(t, knows(door{mode: reads}, first), on.folder)
		on.fill(t)
		asked := 0
		machine := place{frees: func(of string) {
			if asked++; of != "lived" {
				t.Errorf("room is asked for %q", of)
			}
			on.free(t)
		}}
		s = enter(t, knows(door{mode: makes, locks: true, on: machine, asks: on.asks}, first, second), on.folder)
		if asked != 1 || s.Instance() != "lived" {
			t.Errorf("room was asked for %d times, and the store is of %q", asked, s.Instance())
		}
		closed(t, reader)
	})
}

// TestADiskIsAskedAboutWhatSQLiteCouldNotWrite, and about nothing that it could not read.
func TestADiskIsAskedAboutWhatSQLiteCouldNotWrite(t *testing.T) {
	for number, want := range map[int]bool{
		0: false, sqlite3.SQLITE_CORRUPT: false, sqlite3.SQLITE_BUSY: false, sqlite3.SQLITE_IOERR_READ: false, sqlite3.SQLITE_IOERR_SHORT_READ: false,
		sqlite3.SQLITE_IOERR_WRITE: true, sqlite3.SQLITE_IOERR_FSYNC: true, sqlite3.SQLITE_IOERR_SHMSIZE: true, sqlite3.SQLITE_IOERR_SHMOPEN: true,
		sqlite3.SQLITE_CANTOPEN: true,
	} {
		if got := mayBeFull(number); got != want {
			t.Errorf("the disk is asked about the error %d: %v; want %v", number, got, want)
		}
	}
}

func replace(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"database/sql/driver"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/rhobuild/runpool/v2/internal/state/internal/seam"
)

// startsOnceThereIsRoom starts a controller on a full disk, and wants it to ask for room
// once and to open the store as it was.
func startsOnceThereIsRoom(t *testing.T, on disk, instance string) *Store {
	t.Helper()
	on.fill(t)
	asked := 0
	s := enter(t, place{frees: func(of string) {
		if asked++; of != instance {
			t.Errorf("room is asked for the instance %q; want %q", of, instance)
		}
		on.free(t)
	}}.opens(on), on.folder)
	if asked != 1 || s.Instance() != instance {
		t.Errorf("room was asked for %d times, and the store is of %q; want %q", asked, s.Instance(), instance)
	}
	holds(t, s, "PRAGMA integrity_check", "ok")
	return s
}

// TestAStoreThatStoppedOnAFullDiskIsNotDamaged: as the controller ends, SQLite takes the
// log into the file from the first page on, and finds no room for the pages at the end.
// Then the file alone says a length that it does not have.
func TestAStoreThatStoppedOnAFullDiskIsNotDamaged(t *testing.T) {
	onEachDisk(t, func(t *testing.T, on disk) {
		s := enter(t, controller(counted), on.folder)
		long := strings.Repeat("x", 2*pageSize)
		update(t, s, func(tx *Tx) error { return count(tx, long, 1) })
		on.fill(t)
		if err := s.Close(); err != nil {
			t.Logf("it ends with %v", err)
		}
		here := contents(t, on.folder)
		_, _, _, err := numbers(t.Context(), filepath.Join(on.folder, File), alone)
		if halfway := here[File+"-wal"] != ""; halfway != (code(err) == sqlite3.SQLITE_CORRUPT) {
			t.Errorf("the log is still there: %v, and the file alone says %v", halfway, err)
		}
		if err := forget(filepath.Join(on.folder, File+"-shm")); err != nil { // its room may be enough for the next one
			t.Fatal(err)
		}
		s = startsOnceThereIsRoom(t, on, s.Instance())
		if got := counts(t, s)[long]; got != 1 {
			t.Errorf("the store has %d changes; want 1", got)
		}
		closed(t, s)
	})
}

// inItsLog is SQLite of a first start, and does something at the moment at which the new
// store is whole and in its log alone.
type inItsLog struct {
	driver.Connector
	do func()
}

func (i inItsLog) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := i.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return conn, conn.(sqlite.AuthorizerRegisterer).RegisterAuthorizer(
		func(action sqlite.AuthorizerActionCode, name, _, _, _ string) sqlite.AuthorizerReturnCode {
			if action == sqlite.AuthPragma && name == "wal_checkpoint" {
				i.do()
			}
			return sqlite.AuthorizerOK
		})
}

// TestAStoreThatIsAllInItsLogIsNotDamaged: a first start leaves it so when its disk has
// room for the log and not for the file. The file alone has one page then, and the length
// of all.
func TestAStoreThatIsAllInItsLogIsNotDamaged(t *testing.T) {
	onEachDisk(t, func(t *testing.T, on disk) {
		made := t.TempDir()
		by := door{mode: makes, locks: true, between: seam.Put(func(sqlite driver.Connector) driver.Connector {
			return inItsLog{sqlite, func() { asKilled(t, made, on.folder) }}
		})}
		instance := enter(t, knows(by, counted), made).Instance()
		here := contents(t, on.folder)
		if len(here[File+"-wal"]) <= len(here[File]) {
			t.Fatalf("the file has %d bytes and the log %d", len(here[File]), len(here[File+"-wal"]))
		}
		closed(t, startsOnceThereIsRoom(t, on, instance))
	})
}

// TestAStoreThatWasCutInAChangeIsNotDamaged. Its pages do not fit together until who
// writes has undone the change, so on some disks no instance is known, and no room is made.
func TestAStoreThatWasCutInAChangeIsNotDamaged(t *testing.T) {
	onEachDisk(t, func(t *testing.T, on disk) {
		files, _ := cutInAChange(t)
		for name, text := range files {
			replace(t, on.folder, name, text)
		}
		on.fill(t)
		machine := place{frees: func(string) { on.free(t) }}
		by := knows(door{mode: makes, locks: true, on: machine, asks: on.asks}, form1)
		s, err := by(t.Context(), on.folder)
		if err != nil {
			wants(t, err, ErrDiskFull)
			if errors.Is(err, ErrDamaged) {
				t.Errorf("the refusal is %v", err)
			}
			on.free(t)
			s = enter(t, by, on.folder)
		}
		if s.Instance() != "lived" {
			t.Errorf("the store has the instance %q", s.Instance())
		}
		closed(t, s)
	})
}

// TestToAskWhoseAStoreIsChangesNothing, with a log beside the file and with none.
func TestToAskWhoseAStoreIsChangesNothing(t *testing.T) {
	for _, killed := range []bool{false, true} {
		dir := t.TempDir()
		instance := left(t, dir, killed)
		before := contents(t, dir)
		if got, err := whose(t.Context(), filepath.Join(dir, File), 1); err != nil || got != instance {
			t.Errorf("it is of %q, %v; want %q", got, err, instance)
		}
		unchanged(t, dir, before)
	}
}

// TestARowThatBreaksARuleIsNotDamage, neither with room nor with none.
func TestARowThatBreaksARuleIsNotDamage(t *testing.T) {
	dir := t.TempDir()
	instance := left(t, dir, false)
	byHand(t, dir, "PRAGMA ignore_check_constraints = 1; UPDATE host SET admission_state = 'neither'")
	closed(t, enter(t, controller(counted), dir))
	if got, err := whose(t.Context(), filepath.Join(dir, File), 1); err != nil || got != instance {
		t.Errorf("it is of %q, %v; want %q", got, err, instance)
	}
}

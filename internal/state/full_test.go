// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	sqlite3 "modernc.org/sqlite/lib"
)

// smallDisk is a folder on a disk that a test may fill. No computer has one by
// itself, so the job of CI that makes it gives it here.
var smallDisk = flag.String("small-disk", "", "a folder on a disk of some MiB, which a test fills")

// mebibyte is a row larger than what is left on any disk of these tests.
var mebibyte = strings.Repeat("x", 1<<20)

// TestAStatementThatFailsEndsItsChange has a caller that hides the error and
// goes on. SQLite ends the transaction when no page is left for a new row, so
// what the caller writes next would be kept, with no end of its change.
func TestAStatementThatFailsEndsItsChange(t *testing.T) {
	const large = "INSERT INTO changes VALUES (1, ?, 1)"
	for name, ask := range map[string]func(*Tx) error{
		"that gives nothing": func(tx *Tx) error {
			_, err := tx.tx.ExecContext(tx.ctx, large, mebibyte)
			return err
		},
		"that gives a row": func(tx *Tx) error {
			return tx.tx.QueryRowContext(tx.ctx, large+" RETURNING place", mebibyte).Err()
		},
		"that gives rows": func(tx *Tx) error {
			rows, err := tx.tx.QueryContext(tx.ctx, large+" RETURNING place", mebibyte)
			if err != nil {
				return err
			}
			defer rows.Close()
			return rows.Err()
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := enter(t, controller(counted), t.TempDir())
			var pages int
			if err := s.db.QueryRow("PRAGMA max_page_count = 1").Scan(&pages); err != nil { // no fewer than it has
				t.Fatal(err)
			}
			err := s.Update(t.Context(), func(tx *Tx) error {
				if err := rename(tx, "before"); err != nil {
					t.Error(err)
				}
				if err := ask(tx); code(err) != sqlite3.SQLITE_FULL {
					t.Errorf("a row that has no room gives %v", err)
				}
				wants(t, rename(tx, "after"), sql.ErrTxDone)
				return nil
			})
			if code(err) != sqlite3.SQLITE_FULL {
				t.Errorf("the change ended with %v; want what failed in it", err)
			}
			if got := named(t, s); got != s.Instance() {
				t.Errorf("the store has %q, of a change that ended with an error", got)
			}
			update(t, s, func(tx *Tx) error { return count(tx, "the next", 1) })
		})
	}
}

// TestAReadThatFailsOnItsWayEndsItsChange takes the log away while rows are read,
// and gives it back. SQLite has ended the transaction, and only whoever reads has
// that error. When he hides it, what he asks next would be kept alone.
func TestAReadThatFailsOnItsWayEndsItsChange(t *testing.T) {
	const after = "UPDATE host SET instance = 'after' RETURNING instance"
	for name, ask := range map[string]func(*Tx) error{
		"and he asks for nothing more": func(*Tx) error { return sql.ErrTxDone },
		"and he asks for a change":     func(tx *Tx) error { return rename(tx, "after") },
		"and he asks for a row":        func(tx *Tx) error { return tx.tx.QueryRowContext(tx.ctx, after).Err() },
		"and he asks for rows": func(tx *Tx) error {
			rows, err := tx.tx.QueryContext(tx.ctx, after)
			if err != nil {
				return err
			}
			defer rows.Close()
			return rows.Err()
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			s := enter(t, controller(counted), dir)
			update(t, s, func(tx *Tx) error {
				_, err := tx.tx.ExecContext(tx.ctx, `INSERT INTO changes
					WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 400) SELECT i, hex(zeroblob(1000)) || i, i FROM n`)
				return err
			})
			if _, err := s.db.Exec("PRAGMA cache_size = 1"); err != nil { // so each page is read when its rows are
				t.Fatal(err)
			}
			err := s.Update(t.Context(), func(tx *Tx) error {
				if err := rename(tx, "before"); err != nil {
					t.Error(err)
				}
				if err := readWithNoLog(t, tx, dir); code(err)&0xff != sqlite3.SQLITE_IOERR {
					t.Errorf("a read with no log ends with %v", err)
				}
				wants(t, ask(tx), sql.ErrTxDone)
				return nil
			})
			wants(t, err, errUndone)
			if got := named(t, s); got != s.Instance() {
				t.Errorf("the store has %q, of a change that ended with an error", got)
			}
		})
	}
}

// readWithNoLog reads all the changes, and has the log only for the first.
func readWithNoLog(t *testing.T, tx *Tx, dir string) error {
	t.Helper()
	rows, err := tx.tx.QueryContext(tx.ctx, "SELECT who FROM changes ORDER BY place")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Error("there is no first row")
	}
	path := filepath.Join(dir, File+"-wal")
	log := []byte(contents(t, dir)[File+"-wal"])
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
	}
	if err := os.WriteFile(path, log, 0o600); err != nil {
		t.Fatal(err)
	}
	return rows.Err()
}

// TestNoStatementIsPrepared, since what fails each time that it runs is seen by
// nobody who would end the change.
func TestNoStatementIsPrepared(t *testing.T) {
	s := enter(t, controller(counted), t.TempDir())
	update(t, s, func(tx *Tx) error {
		prepared, err := tx.tx.PrepareContext(tx.ctx, "DELETE FROM changes")
		if err == nil {
			defer prepared.Close()
			t.Error("a statement was prepared")
		}
		return nil
	})
}

// disk is one that is filled, and that has room again.
type disk struct {
	folder string
	asks   func(dir string) error // what a door asks it, when it is no real one
	fails  int                    // the error that SQLite makes of it
	fill   func(t *testing.T)
	free   func(t *testing.T)
}

// limited is a disk on any computer: the system refuses to let the log of the
// store grow, or any other file of this process.
func limited(t *testing.T) disk {
	var was syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &was); err != nil {
		t.Fatal(err)
	}
	set := func(t *testing.T, size uint64) {
		t.Helper()
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: size, Max: was.Max}); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	return disk{
		folder: dir,
		asks: func(dir string) error {
			err := tryRoom(dir)
			if errors.Is(err, syscall.EFBIG) { // the word of the system for this limit
				return fmt.Errorf("%w: %w", syscall.ENOSPC, err)
			}
			return err
		},
		fails: sqlite3.SQLITE_IOERR,
		fill: func(t *testing.T) {
			log := len(contents(t, dir)[File+"-wal"])
			// One page of a change, and neither the next nor the index of the log, which
			// begins with 32 KiB.
			set(t, min(uint64(log)+6000, 30000))
		},
		free: func(t *testing.T) { set(t, was.Cur) },
	}
}

// small is a real disk, filled by the files of somebody else.
func small(t *testing.T) disk {
	dir, err := os.MkdirTemp(*smallDisk, "state")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	others := filepath.Join(dir, "others")
	return disk{
		folder: mkdir(t, dir, "state"),
		fails:  sqlite3.SQLITE_FULL,
		fill: func(t *testing.T) {
			file, err := os.Create(others)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			// What a disk holds back for its own use may be free once it has written
			// all, so it is full when it takes nothing more after that.
			for wrote := true; wrote; {
				wrote = false
				for err = nil; err == nil; {
					if _, err = file.WriteString(mebibyte[:4096]); err == nil {
						wrote = true
					}
				}
				if !errors.Is(err, syscall.ENOSPC) {
					t.Fatalf("the disk is not filled: %v", err)
				}
				if err := file.Sync(); err != nil {
					t.Fatal(err)
				}
			}
		},
		free: func(t *testing.T) {
			if err := errors.Join(os.Remove(others), toDisk(dir)); err != nil {
				t.Fatal(err)
			}
		},
	}
}

func TestAFullDiskLeavesTheStoreWhole(t *testing.T) {
	t.Run("a limit of the system", func(t *testing.T) {
		if inOneProcess(t) {
			livesThrough(t, limited(t))
		}
	})
	if *smallDisk != "" {
		t.Run("a small disk", func(t *testing.T) { livesThrough(t, small(t)) })
	}
}

// livesThrough has a change fail while it is made, since it is larger than what
// SQLite holds in memory, others as they are kept, and then a start.
func livesThrough(t *testing.T, disk disk) {
	s := enter(t, controller(counted), disk.folder)
	reader := enter(t, knows(door{mode: reads}, counted), disk.folder)
	change := func(n int) error {
		return s.Update(t.Context(), func(tx *Tx) error { return count(tx, theController, n) })
	}
	sees := func(when string, want int) {
		t.Helper()
		for who, s := range map[string]*Store{"who writes": s, "who reads": reader} {
			if got := counts(t, s)[theController]; got != want {
				t.Errorf("%s, %s sees %d changes; want %d", when, who, got, want)
			}
		}
	}
	if err := change(1); err != nil {
		t.Fatal(err)
	}
	disk.fill(t)
	err := s.Update(t.Context(), func(tx *Tx) error {
		for n := range 8 {
			if err := count(tx, fmt.Sprint(n, mebibyte), 1); err != nil {
				return err
			}
		}
		return nil
	})
	if code(err)&0xff != disk.fails {
		t.Errorf("a change larger than the disk ends with %v", err)
	}
	sees("after a change that failed as it was made", 1)
	kept := 1
	for err = change(2); err == nil && kept < 100; err = change(kept + 1) {
		kept++
	}
	if code(err)&0xff != disk.fails || !strings.HasPrefix(err.Error(), "commit: ") {
		t.Errorf("change %d on a full disk ends with %v", kept+1, err)
	}
	sees("after a change that failed as it was kept", kept)
	disk.free(t)
	if err := change(kept + 1); err != nil {
		t.Errorf("with room again: %v", err)
	}
	sees("with room again", kept+1)
	closed(t, reader)
	closed(t, s)

	disk.fill(t)
	err = refused(t, knows(door{mode: makes, locks: true, asks: disk.asks}, counted), disk.folder)
	wants(t, err, ErrDiskFull)
	if code(err) == sqlite3.SQLITE_IOERR_SHMSIZE && !strings.Contains(err.Error(), "as when the disk is full") {
		t.Errorf("who may not ask the disk is told %v", err)
	}
	disk.free(t)
	s = enter(t, controller(counted), disk.folder)
	if got := counts(t, s)[theController]; got != kept+1 {
		t.Errorf("the next start finds %d changes; want %d", got, kept+1)
	}
	holds(t, s, "PRAGMA integrity_check", "ok")
	closed(t, s)
}

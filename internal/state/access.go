// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"syscall"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// What access(2) is asked for. Each system has the same numbers.
const (
	toRead  = 4
	toWrite = 2
	toEnter = 1
)

// filesOf gives a store, and then what SQLite makes beside it and a kill leaves there: the
// log, its index, and the journal of a store that has no log.
func filesOf(path string) []string {
	return []string{path, path + "-wal", path + "-shm", path + "-journal"}
}

// writable asks the system whether a store takes a change, since SQLite opens for
// reading a file that may not be written, and says so at the first change. It does the
// same with those that a kill leaves beside it.
func writable(path string) error {
	return cmp.Or(forbidden(filesOf(path), toRead|toWrite, "written"), roomBeside(path))
}

// Writable says why no controller could have the store of a folder, or make one there, by what the system
// lets this program write. It is for who only looks, and changes nothing.
func Writable(dir string) error {
	return cmp.Or(forbidden([]string{filepath.Join(dir, LockFile)}, toRead|toWrite, "written"), writable(filepath.Join(dir, File)))
}

// forbidden gives the first of some files that the system keeps from this program.
func forbidden(files []string, how uint32, done string) error {
	for _, file := range files {
		if err := syscall.Access(file, how); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s may not be %s: %w", filepath.Base(file), done, err)
		}
	}
	return nil
}

func roomBeside(path string) error {
	if err := syscall.Access(filepath.Dir(path), toWrite|toEnter); err != nil {
		return fmt.Errorf("its folder may not be written, where SQLite makes two files beside it: %w", err)
	}
	return nil
}

// code is the number of an error of SQLite, or 0 for any other and for none.
func code(err error) int {
	var failure *sqlite.Error
	if errors.As(err, &failure) {
		return failure.Code()
	}
	return 0
}

// wasCut says of the error of a look whether SQLite has to undo a change first, which a kill
// cut and left with its journal beside the store. SQLite says so where it may only read.
// Where it may write it undoes the change, and fails in that when the files take none.
func wasCut(err error) bool {
	switch code(err) {
	case sqlite3.SQLITE_READONLY_ROLLBACK, sqlite3.SQLITE_IOERR_WRITE, sqlite3.SQLITE_IOERR_TRUNCATE:
		return true
	}
	return false
}

// busy says whether SQLite gave up what another program keeps from it.
func busy(err error) bool { return code(err)&0xff == sqlite3.SQLITE_BUSY }

// because puts before an error of SQLite what the system says, or what to do.
// SQLite names no permission, and calls a disk that is full one that fails.
func because(path string, err error) error {
	var reason error
	if busy(err) {
		reason = errors.New("another program holds the state")
	}
	switch code(err) {
	case sqlite3.SQLITE_CORRUPT, sqlite3.SQLITE_READONLY:
		// The system lets it be written, so the second is of a first page that asks for
		// a later SQLite.
		reason = ErrDamaged
	case sqlite3.SQLITE_IOERR_SHMSIZE:
		reason = errors.New("SQLite cannot fill the files that it makes beside it, as when the disk is full")
	case sqlite3.SQLITE_READONLY_ROLLBACK:
		reason = ErrCut
	case sqlite3.SQLITE_CANTOPEN, sqlite3.SQLITE_READONLY_DIRECTORY:
		reason = cmp.Or(forbidden(filesOf(path), toRead, "read"), roomBeside(path))
	}
	if reason == nil {
		return err
	}
	return fmt.Errorf("%w (%w)", reason, err)
}

// located is because for who has the store open, and names its file.
func (s *Store) located(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", s.path, because(s.path, err))
}

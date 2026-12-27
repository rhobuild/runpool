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

// writable asks the system whether a store takes a change, since SQLite opens for
// reading a file that may not be written, and says so at the first change. It does the
// same with the two that a kill leaves beside it.
func writable(path string) error {
	for _, file := range []string{path, path + "-wal", path + "-shm"} {
		if err := syscall.Access(file, toRead|toWrite); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s may not be written: %w", filepath.Base(file), err)
		}
	}
	return roomBeside(path)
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
	case sqlite3.SQLITE_CANTOPEN, sqlite3.SQLITE_READONLY_DIRECTORY:
		if no := syscall.Access(path, toRead); no != nil {
			reason = fmt.Errorf("it may not be read: %w", no)
		}
		reason = cmp.Or(reason, roomBeside(path))
	}
	if reason == nil {
		return err
	}
	return fmt.Errorf("%w (%w)", reason, err)
}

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

// writable asks the system whether a store takes a change, since SQLite opens a
// file that may not be written for reading, and says so at the first change.
func writable(path string) error {
	if err := syscall.Access(path, toRead|toWrite); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("it may not be written: %w", err)
	}
	return roomBeside(path)
}

func roomBeside(path string) error {
	if err := syscall.Access(filepath.Dir(path), toWrite|toEnter); err != nil {
		return fmt.Errorf("its folder may not be written, where SQLite makes two files beside it: %w", err)
	}
	return nil
}

// because puts before an error of SQLite what the system says. SQLite names no
// permission, and calls a disk that is full one that fails.
func because(path string, err error) error {
	var failure *sqlite.Error
	if !errors.As(err, &failure) {
		return err
	}
	var reason error
	switch failure.Code() {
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

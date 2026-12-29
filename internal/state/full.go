// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	sqlite3 "modernc.org/sqlite/lib"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// ErrDiskFull is of a controller that finds no room on the disk of its folder, also once
// its machine was asked for some, and of a command, which asks for none.
var ErrDiskFull = errors.New("the disk has no room for the state")

// beside is more than SQLite makes beside a store to open it, which is 32 KiB for each
// 16 MiB of its log.
const beside = 1 << 20

// enterFreeing goes on from an opening that failed. When the disk had no room it asks the
// machine for some, and opens the store once more.
func (s *Store) enterFreeing(ctx context.Context, by door, forms []string, failed error) error {
	if by.on == nil || !errors.Is(failed, ErrDiskFull) {
		return failed
	}
	if s.db != nil {
		if err := s.db.Close(); err != nil {
			return errors.Join(failed, err)
		}
		s.db = nil
	}
	instance, err := whose(ctx, s.path, len(forms))
	switch {
	case err != nil:
		return fmt.Errorf("%w (%w)", because(s.path, err), failed)
	case instance == "":
		return failed
	}
	if err := s.claim(ctx, by.on, instance); err != nil {
		return fmt.Errorf("%w (%w)", err, failed)
	}
	by.on.Free(ctx, instance)
	return by.judge(s.path, because(s.path, s.enter(ctx, by, forms)))
}

// judge says of a failure that the disk has no room, when that is what the system says. A
// command beside the controller writes nothing to ask the disk.
func (by door) judge(path string, failed error) error {
	number := code(failed)
	if number == sqlite3.SQLITE_FULL || full(failed) || !by.locks && noneBeside(path, number) {
		return fmt.Errorf("%w: %w", ErrDiskFull, failed)
	}
	if !by.locks || !mayBeFull(number) {
		return failed
	}
	if said := by.room(path); full(said) {
		return fmt.Errorf("%w (%w): %w", ErrDiskFull, said, failed)
	}
	return failed
}

// noneBeside says whether SQLite had no room for the files beside a store. It has a number
// for one that it cannot fill. Of one that it cannot make, the disk says how many it takes.
func noneBeside(path string, number int) bool {
	var on syscall.Statfs_t
	return number == sqlite3.SQLITE_IOERR_SHMSIZE ||
		number&0xff == sqlite3.SQLITE_CANTOPEN && syscall.Statfs(filepath.Dir(path), &on) == nil && on.Files > 0 && on.Ffree == 0
}

// room asks the disk of a store whether it takes what SQLite makes beside it.
func (by door) room(path string) error {
	ask := by.asks
	if ask == nil {
		ask = tryRoom
	}
	return ask(filepath.Dir(path))
}

// mayBeFull is of the errors that SQLite gives for a file that it cannot make or fill, by
// which nobody tells a disk that is full from one that fails, or from a permission. It has
// a number for a full disk alone only where it writes in the store or its log.
func mayBeFull(number int) bool {
	switch number {
	case sqlite3.SQLITE_IOERR_READ, sqlite3.SQLITE_IOERR_SHORT_READ:
		return false // It read, which takes no room.
	}
	return number&0xff == sqlite3.SQLITE_IOERR || number&0xff == sqlite3.SQLITE_CANTOPEN
}

// full says whether the system refuses for want of room, on the whole disk or for one
// owner or folder.
func full(err error) bool { return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) }

// tryRoom takes from the disk of a folder the room that SQLite needs, and gives it back.
// It writes, since the numbers of a disk leave out what is kept for others, and what one
// folder alone may take.
func tryRoom(dir string) error {
	return unnamed(dir, func(file *os.File) error { return fill(file) })
}

// unnamed gives do a new file of a folder that has lost its name, so a kill leaves nothing.
func unnamed(dir string, do func(file *os.File) error) (err error) {
	file, err := os.CreateTemp(dir, "room-*")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if err := os.Remove(file.Name()); err != nil {
		return err
	}
	return do(file)
}

// fill writes in a file all that SQLite may need, and waits for the disk, which may find
// only then that it has no room. The bytes are drawn, since a disk may keep equal ones in
// no room at all.
func fill(file interface {
	io.Writer
	Sync() error
}) error {
	bytes := make([]byte, beside)
	if _, err := rand.Read(bytes); err != nil {
		return err
	}
	_, err := file.Write(bytes)
	return cmp.Or(err, file.Sync())
}

// whose gives the instance that a store is of, and an empty one when no store was made
// yet. It refuses what no room opens: a store that is damaged, or newer, or that may not
// be written.
//
// It reads the log with the file, as SQLite does, and makes nothing. The file alone would
// not do: SQLite takes the log into it from the first page on, so what a full disk cut
// there says a length that it does not have. No lock is taken, so a command that writes
// in this very moment may be read halfway, and the next start reads it again.
func whose(ctx context.Context, path string, known int) (string, error) {
	if err := writable(path); err != nil {
		return "", err
	}
	form, err := look(ctx, path, untouched, known)
	if err != nil || form == 0 {
		return "", err
	}
	if err := intactBy(ctx, path, untouched); err != nil {
		return "", err
	}
	db, err := connect(path, untouched)
	if err != nil {
		return "", err
	}
	defer db.Close()
	return instanceOf(ctx, sqlitedb.New(db))
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// LockFile is what a controller holds in the folder of its store, and a command that
// takes its place. Its name never changes, so two versions do not work on one folder at
// once.
const LockFile = "runpool.lock"

// ErrLocked is of a folder that somebody else holds.
var ErrLocked = errors.New("a controller of Runpool, or a command that takes its place, uses this folder: stop it first")

// hold takes the lock or refuses at once. The kernel lets go of it when the
// program ends, however it ends, so a crash leaves nothing to clean.
func hold(dir string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, LockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		return nil, &os.PathError{Op: "lock", Path: f.Name(), Err: err}
	}
	return f, nil
}

// release lets go of the lock and leaves its file: to delete it would let two
// programs hold two files of one name. A program that was just started has a
// copy of the open file for a moment, so to close ours is not enough.
func release(f *os.File) error {
	return errors.Join(syscall.Flock(int(f.Fd()), syscall.LOCK_UN), f.Close())
}

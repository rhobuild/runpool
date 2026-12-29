// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

func TestOneControllerHoldsAVolume(t *testing.T) {
	dir := t.TempDir()
	for first, by := range map[string]opener{"open": Open, "existing": existing} {
		if first == "existing" {
			closed(t, enter(t, Open, dir)) // it makes none
		}
		holds := enter(t, by, dir)
		for name, by := range openers {
			if name == "open" || name == "existing" {
				wants(t, refused(t, by, dir), ErrLocked)
				continue
			}
			closed(t, enter(t, by, dir)) // it asks for no lock, and takes none away
		}
		wants(t, refused(t, Open, dir), ErrLocked)
		closed(t, holds)
	}
	enter(t, Open, dir)
}

// TestAControllerWaitsForTheLastChange closes a store while a change of it goes
// on: until that one ends, nobody else may hold the folder.
func TestAControllerWaitsForTheLastChange(t *testing.T) {
	dir := t.TempDir()
	s := enter(t, Open, dir)
	endsWhileItChanges(t, s, dir, s.Close)
	if got := enter(t, Open, dir).Instance(); got != "the last" {
		t.Errorf("the next controller finds %q", got)
	}
}

func TestARemovalWaitsForTheLastChange(t *testing.T) {
	dir := t.TempDir()
	s := enter(t, Open, dir)
	endsWhileItChanges(t, s, dir, func() error { return s.Remove(t.Context()) })
	has(t, dir, LockFile)
}

func endsWhileItChanges(t *testing.T, s *Store, dir string, end func() error) {
	t.Helper()
	ended := make(chan struct{})
	if err := s.Update(t.Context(), func(tx *Tx) error {
		go func() {
			defer close(ended)
			if err := end(); err != nil {
				t.Error(err)
			}
		}()
		for s.running.TryRLock() { // until it waits
			s.running.RUnlock()
			select {
			case <-ended:
				t.Error("it was closed while a change went on")
				return nil
			default:
				runtime.Gosched()
			}
		}
		wants(t, refused(t, Open, dir), ErrLocked)
		return rename(tx, "the last")
	}); err != nil {
		t.Error(err)
	}
	<-ended
}

// TestALockEndsWithItsStore gives the file of the lock to somebody else, as a
// program that was just started has it for a moment.
func TestALockEndsWithItsStore(t *testing.T) {
	dir := t.TempDir()
	s := enter(t, Open, dir)
	child, err := syscall.Dup(int(s.lock.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(child)
	closed(t, s)
	closed(t, enter(t, Open, dir))
}

// TestVersionOneAndThisOneShareALock: a controller of 1.x that still runs holds
// the folder, also before it has made its store there, and so does one of this
// version. 1.x opens a file of this name, and asks for its lock in this way.
func TestVersionOneAndThisOneShareALock(t *testing.T) {
	dir := t.TempDir()
	lockOf1x := func() (*os.File, error) {
		f, err := os.OpenFile(filepath.Join(dir, "runpool.lock"), os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f, syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	}
	former, err := lockOf1x()
	if err != nil {
		t.Fatal(err)
	}
	wants(t, refused(t, Open, dir), ErrLocked)
	if err := syscall.Flock(int(former.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	enter(t, Open, dir)
	_, err = lockOf1x()
	wants(t, err, syscall.EWOULDBLOCK)
}

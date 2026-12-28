// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

// place is a machine that makes room as a test says, and gives each instance to whoever
// claims it, unless the test has something to say of that too.
type place struct {
	frees  func(instance string)
	claims func(instance string) (io.Closer, error)
}

func (p place) Free(_ context.Context, instance string) { p.frees(instance) }

func (p place) Claim(_ context.Context, instance string) (io.Closer, error) {
	if p.claims == nil {
		return io.NopCloser(nil), nil
	}
	return p.claims(instance)
}

// nothing fails a test in which room is asked for.
func nothing(t *testing.T) func(string) {
	return func(string) { t.Error("room was asked for") }
}

// had is an instance that somebody has until it is closed.
type had func() error

func (h had) Close() error { return h() }

// opens is OpenOn this machine, on a disk that may be full.
func (p place) opens(on disk) opener {
	return knows(door{mode: makes, locks: true, on: p, asks: on.asks}, counted)
}

// TestTheInstanceIsLetGoBeforeTheFolder, once, after a store that served and after a start
// that was refused: whoever comes into the folder finds the instance free.
func TestTheInstanceIsLetGoBeforeTheFolder(t *testing.T) {
	onEachDisk(t, func(t *testing.T, on disk) {
		instance := left(t, on.folder, true)
		claimed, gone := 0, 0
		machine := place{frees: func(string) {}, claims: func(of string) (io.Closer, error) {
			if claimed++; of != instance {
				t.Errorf("the instance %q is claimed; want %q", of, instance)
			}
			return had(func() error {
				gone++
				wants(t, refused(t, existing, on.folder), ErrLocked)
				return nil
			}), nil
		}}
		on.fill(t)
		wants(t, refused(t, machine.opens(on), on.folder), ErrDiskFull)
		if claimed != 1 || gone != 1 {
			t.Errorf("a start that was refused claimed its instance %d times, and let it go %d times", claimed, gone)
		}
		machine.frees = func(string) { on.free(t) }
		s := enter(t, machine.opens(on), on.folder)
		if claimed != 2 || gone != 1 {
			t.Errorf("a store that is open claimed its instance %d times, and let it go %d times", claimed-1, gone-1)
		}
		closed(t, s)
		closed(t, s)
		if gone != 2 {
			t.Errorf("a store that was closed let its instance go %d times", gone-1)
		}
	})
}

// TestAFirstStartHasTheInstanceThatItMakes, as any other one: the folder may be copied while
// it serves.
func TestAFirstStartHasTheInstanceThatItMakes(t *testing.T) {
	var claimed []string
	s := enter(t, place{frees: nothing(t), claims: func(of string) (io.Closer, error) {
		claimed = append(claimed, of)
		return io.NopCloser(nil), nil
	}}.opens(disk{}), t.TempDir())
	if !slices.Equal(claimed, []string{s.Instance()}) {
		t.Errorf("the store of %q claimed %q", s.Instance(), claimed)
	}
}

// TestAStoreWhoseInstanceSomebodyHasIsNotMoved: it is a copy, and stays of the version that
// the other one is of.
func TestAStoreWhoseInstanceSomebodyHasIsNotMoved(t *testing.T) {
	taken := errors.New("somebody else has it")
	dir := lived(t, first)
	before := contents(t, dir)[File]
	machine := place{frees: nothing(t), claims: func(string) (io.Closer, error) { return nil, taken }}
	wants(t, refused(t, knows(door{mode: makes, locks: true, on: machine}, first, second), dir), taken)
	after := contents(t, dir)
	if _, there := after["before-form-2.db"]; there || after[File] != before {
		t.Errorf("a copy is there: %t; the file is the same: %t", there, after[File] == before)
	}
}

// TestAStoreWhoseInstanceSomebodyHasStaysClosed, and no room is made for it: what would be
// removed is of the other one.
func TestAStoreWhoseInstanceSomebodyHasStaysClosed(t *testing.T) {
	taken := errors.New("somebody else has it")
	machine := place{frees: nothing(t), claims: func(string) (io.Closer, error) { return nil, taken }}
	onEachDisk(t, func(t *testing.T, on disk) {
		left(t, on.folder, true)
		on.fill(t)
		err := refused(t, machine.opens(on), on.folder)
		on.free(t)
		wants(t, err, taken)
		wants(t, err, ErrDiskFull)
		wants(t, refused(t, machine.opens(on), on.folder), taken)
		if strings.Contains(err.Error(), "\n") {
			t.Errorf("the refusal has several lines: %v", err)
		}
		closed(t, enter(t, place{frees: nothing(t)}.opens(on), on.folder)) // It let go of the folder.
	})
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package consistency

import (
	"errors"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/store"
	"github.com/rhobuild/runpool/v2/internal/version1"
)

// TestWhatVersionOneWritesIsRefused asks the store and the configuration of 1.x
// themselves, which are still in this tree, so that the names by which version 2
// refuses them are theirs. It leaves with them.
func TestWhatVersionOneWritesIsRefused(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(dir, store.DefaultRetryBudget)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"its volume":        version1.Volume(dir),
		"its configuration": version1.Config(config.APIVersion, dir),
	} {
		if r := (*version1.Refusal)(nil); !errors.As(err, &r) {
			t.Errorf("%s is not refused: %v", name, err)
		}
	}
}

// TestVersionOneAndThisOneShareALock: a controller of 1.x that still runs holds
// the folder, also before it has made its store there, and so does one of this
// version.
func TestVersionOneAndThisOneShareALock(t *testing.T) {
	dir := t.TempDir()
	former, err := store.TryAcquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s, err := state.Open(t.Context(), dir); !errors.Is(err, state.ErrLocked) {
		if err == nil {
			s.Close()
		}
		t.Errorf("beside a controller of 1.x the store gives %v; want %v", err, state.ErrLocked)
	}
	if err := former.Release(); err != nil {
		t.Fatal(err)
	}
	s, err := state.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if former, err := store.TryAcquire(dir); !errors.Is(err, store.ErrLockHeld) {
		if err == nil {
			err = former.Release()
		}
		t.Errorf("beside this version the lock of 1.x gives %v; want %v", err, store.ErrLockHeld)
	}
}

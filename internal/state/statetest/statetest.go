// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package statetest lends tests a store that fails in each way in which a real
// one does. It is the real one, and what fails is SQLite below it: so a query
// that is new needs no line here, and what a failure leaves in the store is what
// it leaves in one that serves.
package statetest

import (
	"database/sql/driver"
	"path/filepath"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/internal/seam"
)

// Store is a store in a folder of a test, open as the controller has it. What is
// under test takes the state.Store in it, and the faults reach that one too. No
// other program opens it meanwhile, which SQLite would refuse.
type Store struct {
	*state.Store
	t    testing.TB
	dir  string
	plan *plan
}

// New gives a store with nothing in it, which ends with the test. A test that
// has a call with no answer needs a bubble of testing/synctest, where the limit
// of the store costs no time.
func New(t testing.TB) *Store {
	t.Helper()
	return start(t, t.TempDir())
}

func start(t testing.TB, dir string) *Store {
	t.Helper()
	p := &plan{faults: map[Call]*broken{}, calls: map[Call]int{}}
	s, err := state.OpenThrough(t.Context(), dir, seam.Put(func(sqlite driver.Connector) driver.Connector {
		return connector{sqlite, p}
	}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	clear(p.calls) // those of the opening, which no test can break
	return &Store{s, t, dir, p}
}

// Restart gives the store of the next start, with no fault, after a kill of the
// program that had this one or its end in order. It waits for the calls that go
// on, so the test ends their context first.
func (s *Store) Restart() *Store {
	s.t.Helper()
	if err := s.Close(); err != nil {
		s.t.Fatal(err)
	}
	if file := s.plan.lost; file != nil {
		if err := atomicfile.Replace(filepath.Join(s.dir, state.File), file, 0o600, -1, -1); err != nil {
			s.t.Fatal(err)
		}
	}
	return start(s.t, s.dir)
}

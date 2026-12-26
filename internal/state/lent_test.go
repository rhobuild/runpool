// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// TestALentStoreFailsInTheMiddleOfARead as a real one does: who reads has the
// error of the disk, and the change ends with what the store says when he hides
// it.
func TestALentStoreFailsInTheMiddleOfARead(t *testing.T) {
	errDisk := errors.New("the disk failed")
	for name, goesOn := range map[string]bool{"and he asks for nothing more": false, "and he goes on": true} {
		t.Run(name, func(t *testing.T) {
			s := statetest.New(t)
			s.Break(statetest.Rows, statetest.Times(1, errDisk).After(1))
			if err := s.Update(t.Context(), func(tx *state.Tx) error {
				if err := tx.DisksUnmeasured("before"); err != nil {
					t.Error(err)
				}
				if read, err := tx.Numbers(4); len(read) != 2 || !errors.Is(err, errDisk) {
					t.Errorf("it read %v, and then %v", read, err)
				}
				if goesOn {
					if err := tx.DisksUnmeasured("after"); !errors.Is(err, sql.ErrTxDone) {
						t.Errorf("the next statement gives %v", err)
					}
				}
				return nil
			}); !errors.Is(err, state.ErrUndone) {
				t.Errorf("the change ended with %v", err)
			}
			if err := s.View(t.Context(), func(v *state.View) error {
				host, err := v.Host()
				if host.DisksError != "" {
					t.Errorf("the store has %q", host.DisksError)
				}
				if read, err := v.Numbers(4); len(read) != 4 || err != nil {
					t.Errorf("then it reads %v, and %v", read, err)
				}
				return err
			}); err != nil {
				t.Error(err)
			}
		})
	}
}

// TestAListThatIsCutEndsItsChange: a pool that took the first sets for all of
// them would make the others again, and would leave the other runners to nobody.
func TestAListThatIsCutEndsItsChange(t *testing.T) {
	errDisk := errors.New("the disk failed")
	for name, list := range map[string]func(*state.View) (int, error){
		"sets":    func(v *state.View) (int, error) { all, err := v.Sets(); return len(all), err },
		"runners": func(v *state.View) (int, error) { all, err := v.Runners(); return len(all), err },
	} {
		t.Run(name, func(t *testing.T) {
			s := statetest.New(t)
			if err := s.Update(t.Context(), func(tx *state.Tx) error {
				for _, profile := range []string{"small", "standard", "large"} {
					set, err := tx.AddSet(state.NewSet{Place: state.Place{Number: "41"}, Profile: profile, Architecture: "x64"})
					if err != nil {
						return err
					}
					size := state.Size{CPU: 1, Memory: 1}
					if _, err := tx.AddRunner(state.NewRunner{Name: profile, Purpose: state.ForJob, Set: set.ID, Profile: profile, Image: "sha256:1", Size: size},
						state.Size{CPU: 3, Memory: 3}); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			s.Break(statetest.Rows, statetest.Times(1, errDisk).After(1))
			if err := s.Update(t.Context(), func(tx *state.Tx) error {
				if err := tx.DisksUnmeasured("before"); err != nil {
					t.Error(err)
				}
				if has, err := list(&tx.View); has != 0 || !errors.Is(err, errDisk) {
					t.Errorf("it has %d, and %v", has, err)
				}
				return nil
			}); !errors.Is(err, state.ErrUndone) {
				t.Errorf("the change ended with %v", err)
			}
			if err := s.View(t.Context(), func(v *state.View) error {
				host, err := v.Host()
				has, failed := list(v)
				if host.DisksError != "" || has != 3 {
					t.Errorf("the store has %q, and %d", host.DisksError, has)
				}
				return errors.Join(err, failed)
			}); err != nil {
				t.Error(err)
			}
		})
	}
}

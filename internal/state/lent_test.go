// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/rhobuild/runpool/v2/internal/address"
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
				if err := tx.RecordDisksError("before"); err != nil {
					t.Error(err)
				}
				if read, err := tx.Numbers(4); len(read) != 2 || !errors.Is(err, errDisk) {
					t.Errorf("it read %v, and then %v", read, err)
				}
				if goesOn {
					if err := tx.RecordDisksError("after"); !errors.Is(err, sql.ErrTxDone) {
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

// TestALookBlamesNobodyWhoWrites: it does not wait for them, whatever keeps it. It says which file gave no
// answer, and in what time.
func TestALookBlamesNobodyWhoWrites(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := statetest.New(t)
		s.Break(statetest.Reads, statetest.Never())
		err := s.View(t.Context(), func(*state.View) error { return nil })
		if !errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "another program") ||
			!strings.Contains(err.Error(), state.File+": the state gave no answer in 5s, ") {
			t.Errorf("the look ends with %v", err)
		}
	})
}

// serves makes an image current in which jobs start.
func serves(tx *state.Tx) error {
	return errors.Join(tx.ProposeImage(state.NewImage{Reference: "java", Digest: "1"}),
		tx.RecordImageCheckPassed("java", "1", "2.339.1"), tx.MakeImageCurrent("java", "1"))
}

// TestAListThatIsCutEndsItsChange: a pool that took the first sets for all of
// them would make the others again, and would leave the other runners to nobody.
func TestAListThatIsCutEndsItsChange(t *testing.T) {
	errDisk := errors.New("the disk failed")
	for name, one := range map[string]struct {
		list func(*state.View) (int, error)
		has  int
	}{
		"sets":    {func(v *state.View) (int, error) { all, err := v.ScaleSets(); return len(all), err }, 3},
		"runners": {func(v *state.View) (int, error) { all, err := v.Runners(); return len(all), err }, 3},
		"volumes": {func(v *state.View) (int, error) { all, err := v.Volumes(); return len(all), err }, 3},
		"loops":   {func(v *state.View) (int, error) { all, err := v.Loops(); return len(all), err }, 5},
	} {
		t.Run(name, func(t *testing.T) {
			s := statetest.New(t)
			if err := s.Update(t.Context(), func(tx *state.Tx) error {
				if err := serves(tx); err != nil {
					return err
				}
				for _, profile := range []string{"small", "standard", "large"} {
					set, err := tx.EnsureScaleSet(state.NewScaleSet{
						Target:      state.Target{Server: "github.com", Scope: address.Repository, GitHubID: 71, URL: "https://github.com/example/app"},
						RunnerGroup: state.RunnerGroup{GitHubID: 1}, Profile: profile, Architecture: "x64"})
					if err != nil {
						return err
					}
					size := state.Resources{NanoCPUs: 1, MemoryBytes: 1}
					r, err := tx.AddRunner(state.NewRunner{Name: profile, Purpose: state.ForJob, ScaleSetID: set.ID,
						ImageReference: "java", ImageDigest: "1", Size: size}, state.Resources{NanoCPUs: 3, MemoryBytes: 3})
					if err != nil {
						return err
					}
					if _, err := tx.TakeVolume(r.ID); err != nil {
						return err
					}
				}
				return errors.Join(tx.RecordHeartbeat(state.LoopSessions, ""), tx.RecordHeartbeat(state.LoopCount, ""))
			}); err != nil {
				t.Fatal(err)
			}
			s.Break(statetest.Rows, statetest.Times(1, errDisk).After(1))
			if err := s.Update(t.Context(), func(tx *state.Tx) error {
				if err := tx.RecordDisksError("before"); err != nil {
					t.Error(err)
				}
				if has, err := one.list(&tx.View); has != 0 || !errors.Is(err, errDisk) {
					t.Errorf("it has %d, and %v", has, err)
				}
				return nil
			}); !errors.Is(err, state.ErrUndone) {
				t.Errorf("the change ended with %v", err)
			}
			if err := s.View(t.Context(), func(v *state.View) error {
				host, err := v.Host()
				has, failed := one.list(v)
				if host.DisksError != "" || has != one.has {
					t.Errorf("the store has %q, and %d", host.DisksError, has)
				}
				return errors.Join(err, failed)
			}); err != nil {
				t.Error(err)
			}
		})
	}
}

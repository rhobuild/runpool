// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// TestTheStoreAndTheCountHaveTheSameWords: the store keeps the life of a runner
// and links nothing that decides, so it has words of its own. The count reads
// them as they are.
func TestTheStoreAndTheCountHaveTheSameWords(t *testing.T) {
	for store, count := range map[state.RunnerState]runners.State{
		state.RunnerCreating: runners.Creating, state.RunnerProvisioned: runners.Provisioned, state.RunnerRegistered: runners.Registered,
		state.RunnerFinished: runners.Finished, state.RunnerRemoved: runners.Removed,
	} {
		if string(store) != string(count) {
			t.Errorf("a runner is %q in the store, and %q for the count", store, count)
		}
	}
	for store, count := range map[state.Purpose]runners.Purpose{state.ForJob: runners.Job, state.ForProbe: runners.Probe} {
		if string(store) != string(count) {
			t.Errorf("a runner is for a %q in the store, and for a %q for the count", store, count)
		}
	}
}

// TestTheStoreAndTheScaleSetsHaveTheSameWords: what keeps the scale sets links no
// store, so it has words of its own for their states. It has none for a set that is
// retired, of which it is never told.
func TestTheStoreAndTheScaleSetsHaveTheSameWords(t *testing.T) {
	for store, sets := range map[state.ScaleSetState]scalesets.State{
		state.ScaleSetCreating: scalesets.Creating, state.ScaleSetServing: scalesets.Serving,
		state.ScaleSetFailed: scalesets.Failed, state.ScaleSetRetiring: scalesets.Retiring,
	} {
		if string(store) != string(sets) {
			t.Errorf("a scale set is %q in the store, and %q for what keeps it", store, sets)
		}
	}
}

// TestTheStoreAndTheCountGiveTheSameRoom: who starts a runner asks what is free,
// and the store asks again as it writes the row. If the two differed, each start
// would be decided and refused, once and again.
func TestTheStoreAndTheCountGiveTheSameRoom(t *testing.T) {
	s := statetest.New(t)
	if err := s.Update(t.Context(), serves); err != nil {
		t.Fatal(err)
	}
	draw := rand.New(rand.NewPCG(1, 2))
	given, refused := 0, 0
	for i := range 150 {
		if err := s.Update(t.Context(), func(tx *state.Tx) error {
			all, err := tx.Runners()
			if err != nil {
				return err
			}
			var counted []runners.Runner
			for _, one := range all {
				counted = append(counted, runners.Runner{Size: runners.Resources(one.Size), State: runners.State(one.State)})
			}
			room := state.Resources{NanoCPUs: draw.Int64N(20), MemoryBytes: draw.Int64N(20), SwapBytes: draw.Int64N(20)}
			size := state.Resources{NanoCPUs: 1 + draw.Int64N(4), MemoryBytes: 1 + draw.Int64N(4), SwapBytes: draw.Int64N(4)}
			fits := runners.Resources(size).Fit(runners.Free(runners.Resources(room), runners.Resources{}, counted)) > 0
			set, err := tx.EnsureScaleSet(state.NewScaleSet{
				Target:      state.Target{Server: "github.com", Scope: address.Repository, GitHubID: 41, URL: "https://github.com/example/app"},
				RunnerGroup: state.RunnerGroup{GitHubID: 1}, Profile: "standard", Architecture: labels.X64})
			if err != nil {
				return err
			}
			_, err = tx.AddRunner(state.NewRunner{Name: fmt.Sprint(i), Purpose: state.ForJob, ScaleSetID: set.ID,
				ImageReference: "java", ImageDigest: "1", Size: size}, room)
			switch {
			case fits && err == nil:
				given++
			case !fits && errors.Is(err, state.ErrNoRoom):
				refused++
			default:
				t.Errorf("%+v beside %+v in a room of %+v: it fits is %t for the count, and the store says %v", size, counted, room, fits, err)
			}
			if len(all) == 0 {
				return nil
			}
			return next(tx, all[draw.IntN(len(all))])
		}); err != nil {
			t.Fatal(err)
		}
	}
	if given == 0 || refused == 0 {
		t.Errorf("%d were given a place and %d refused; want some of each", given, refused)
	}
}

// next takes a runner one step on in its life, and to its end from the last one.
func next(tx *state.Tx, one state.Runner) error {
	switch one.State {
	case state.RunnerCreating:
		return tx.MarkRunnerProvisioned(one.ID)
	case state.RunnerProvisioned:
		return tx.MarkRunnerRegistered(one.ID, one.ID, time.Now().Add(time.Hour))
	case state.RunnerRegistered:
		return tx.MarkRunnerFinished(one.ID, state.End{})
	case state.RunnerFinished:
		return tx.MarkRunnerRemoved(one.ID)
	case state.RunnerRemoved:
		return errors.Join(tx.RecordRunnerAbsent(one.ID), tx.RecordJobCompleted(one.ScaleSetID, one.Name, state.Job{}))
	}
	return fmt.Errorf("a runner is %q", one.State)
}

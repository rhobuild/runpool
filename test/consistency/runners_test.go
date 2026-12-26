// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package consistency

import (
	"testing"

	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// TestTheStoreAndTheCountHaveTheSameWords: the store keeps the life of a runner
// and links nothing that decides, so it has words of its own. The count reads
// them as they are.
func TestTheStoreAndTheCountHaveTheSameWords(t *testing.T) {
	for store, count := range map[state.RunnerState]runners.State{
		state.RunnerCreating: runners.Creating, state.RunnerReady: runners.Ready, state.RunnerOrdered: runners.Ordered,
		state.RunnerEnded: runners.Ended, state.RunnerGone: runners.Gone,
	} {
		if string(store) != string(count) {
			t.Errorf("a runner is %q in the store, and %q for the count", store, count)
		}
	}
	for store, count := range map[state.Purpose]runners.Purpose{state.ForJob: runners.Job, state.ForProof: runners.Proof} {
		if string(store) != string(count) {
			t.Errorf("a runner is for a %q in the store, and for a %q for the count", store, count)
		}
	}
}

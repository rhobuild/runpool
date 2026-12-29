// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions_test

import (
	"context"
	"testing"
	"time"
)

// TestTheScaleSetForbidsRunnerSelfUpdate.
//
// A scale set that permits self-update tells its runners to upgrade
// before taking work. The capsule image pins the runner by its digest, so
// a runner that replaces its own binary is not the one that was reviewed.
// Under the restricted network profile it does not even get that far: the egress policy refuses the
// download and the runner fails before the job begins.
//
// The setting is only observable from the created scale set, so this
// creates one through the production adapter and reads it back.
func TestTheScaleSetForbidsRunnerSelfUpdate(t *testing.T) {
	at := against(t).Repository
	gh := newWrapper(t, at)
	raw := newClient(t, at)

	set := makeSet(t, gh, uniqueName(t))

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	created, err := raw.GetRunnerScaleSetByID(ctx, set.ID)
	if err != nil {
		t.Fatalf("read back scale set %d: %v", set.ID, err)
	}
	if created == nil {
		t.Fatalf("scale set %d was created and cannot be read back", set.ID)
	}

	if !created.RunnerSetting.DisableUpdate {
		t.Errorf("scale set %q permits runner self-update; a runner that replaces its "+
			"own binary is not the digest the capsule image pins, and under the "+
			"restricted profile the attempt fails the runner before its job starts",
			created.Name)
	}
}

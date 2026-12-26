// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package architecture

import (
	"slices"
	"strings"
	"testing"
)

const state = module + "/internal/state"

// TestTheStoreNeedsOnlyWhatItKeeps: everything that decides asks the store, so
// it links nothing of ours but what a scale set is called by, which is addresses
// and labels, the refusal of 1.x, and what is in its own folder: the queries, and
// the place where a test stands. That leaves out GitHub's client and Docker's too.
func TestTheStoreNeedsOnlyWhatItKeeps(t *testing.T) {
	want := []string{module + "/internal/address", module + "/internal/labels", state, state + "/internal/seam", state + "/internal/sqlitedb", versionOne}
	var have []string
	for pkg := range deps(t, state) {
		if strings.HasPrefix(pkg, module+"/") {
			have = append(have, pkg)
		}
		for _, sdk := range append([]string{upstream}, engineSDKs...) {
			if strings.HasPrefix(pkg, sdk) {
				t.Errorf("%s links %s", state, pkg)
			}
		}
	}
	slices.Sort(have)
	if !slices.Equal(have, want) {
		t.Errorf("%s links %v of this module; want %v", state, have, want)
	}
}

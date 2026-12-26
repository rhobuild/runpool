// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package architecture

import "testing"

const simulator = adapter + "/simulator"

// TestTheSimulatedGitHubStandsAlone: with the client's own types, or the
// adapter's, the simulator would repeat a mistake of theirs instead of showing
// it.
func TestTheSimulatedGitHubStandsAlone(t *testing.T) {
	linked := deps(t, simulator)
	if !linked[simulator] {
		t.Fatalf("the packages of %s were not read", simulator)
	}
	for _, other := range []string{upstream, adapter} {
		if linked[other] {
			t.Errorf("%s links %s; it speaks the wire form by itself", simulator, other)
		}
	}
}

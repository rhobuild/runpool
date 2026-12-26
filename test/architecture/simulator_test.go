// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package architecture

import (
	"strings"
	"testing"
)

const simulator = adapter + "/simulator"

// TestNoCommandLinksTheSimulatedGitHub: the simulator is for tests alone. An
// import from the product compiles, and would put into a program that is
// released a server that accepts a known token.
func TestNoCommandLinksTheSimulatedGitHub(t *testing.T) {
	commands := 0
	for pkg := range importGraph(t) {
		if !strings.HasPrefix(pkg, module+"/cmd/") {
			continue
		}
		commands++
		if deps(t, pkg)[simulator] {
			t.Errorf("%s links %s, which is for tests alone", pkg, simulator)
		}
	}
	if commands == 0 {
		t.Fatal("no command was found, so nothing was asked")
	}
}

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

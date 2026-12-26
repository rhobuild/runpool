// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package architecture

import (
	"strings"
	"testing"
)

// doubles are what tests alone put in the place of something that is real, and
// what a program that is released would do with each.
var doubles = map[string]string{
	simulator:            "it would hold a server that accepts a known token",
	fakeEngine:           "it would tell of jobs that no engine ran",
	state + "/statetest": "it would lose what its store was told to keep",
}

// TestNoCommandLinksADouble: an import from the product compiles, and nothing
// else would show it.
func TestNoCommandLinksADouble(t *testing.T) {
	graph, commands := importGraph(t), 0
	for double := range doubles {
		if _, there := graph[double]; !there {
			t.Errorf("there is no %s, so nothing is asked of it", double)
		}
	}
	for pkg := range graph {
		if !strings.HasPrefix(pkg, module+"/cmd/") {
			continue
		}
		commands++
		linked := deps(t, pkg)
		for double, harm := range doubles {
			if linked[double] {
				t.Errorf("%s links %s: %s", pkg, double, harm)
			}
		}
	}
	if commands == 0 {
		t.Fatal("no command was found, so nothing was asked")
	}
}

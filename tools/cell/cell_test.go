// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package cell

import (
	"slices"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine/docker"
)

func TestAMachineThatIsAnotherIsTold(t *testing.T) {
	named := Cell{"29.10.2", "overlay2", "none", "24.04", "amd64"}
	if different := named.Differences(named); len(different) > 0 {
		t.Errorf("a machine differs from itself: %q", different)
	}
	if different := named.Differences(Cell{"29.10.1", "containerd", "userns", "26.04", "arm64"}); len(different) != 5 {
		t.Errorf("of a machine that differs in each of its five words it told %q", different)
	}
}

// TestTheOldestEngineIsTheFloor: what is supported begins at a version that a check
// has. Else somebody runs Runpool on an engine on which nothing was tried.
func TestTheOldestEngineIsTheFloor(t *testing.T) {
	if !slices.ContainsFunc(All, func(c Cell) bool { return c.Engine == docker.Floor }) {
		t.Errorf("no machine has %s, the oldest engine that is supported", docker.Floor)
	}
	for _, c := range All {
		if !docker.Supports(c.Engine) {
			t.Errorf("%s has an engine that is not supported", c)
		}
	}
}

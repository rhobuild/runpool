// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package architecture

import (
	"strings"
	"testing"
)

const versionOne = module + "/internal/version1"

// TestWhatTellsVersionOneNeedsNothing: the store and the reader of the
// configuration ask it before they do anything, so it links neither of them,
// nor a driver that could open what it refuses.
func TestWhatTellsVersionOneNeedsNothing(t *testing.T) {
	linked := deps(t, versionOne)
	if !linked[versionOne] {
		t.Fatalf("the packages of %s were not read", versionOne)
	}
	for pkg := range linked {
		first, _, _ := strings.Cut(pkg, "/")
		if pkg != versionOne && strings.Contains(first, ".") {
			t.Errorf("%s links %s; the standard library is all that it needs", versionOne, pkg)
		}
	}
}

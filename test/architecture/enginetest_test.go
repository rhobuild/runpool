// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package architecture

import (
	"strings"
	"testing"
)

const fakeEngine = module + "/internal/engine/enginetest"

// TestTheFakeEngineStandsAlone: with the code of the adapter, or the library
// that it uses, the fake would repeat a mistake of theirs, and the one suite of
// both would call it right.
func TestTheFakeEngineStandsAlone(t *testing.T) {
	linked := deps(t, fakeEngine)
	if !linked[module+"/internal/engine"] {
		t.Fatalf("the packages of %s were not read", fakeEngine)
	}
	for _, other := range append([]string{engineAdapter}, engineSDKs...) {
		for pkg := range linked {
			if strings.HasPrefix(pkg, other) {
				t.Errorf("%s links %s; it keeps the port by itself", fakeEngine, pkg)
			}
		}
	}
}

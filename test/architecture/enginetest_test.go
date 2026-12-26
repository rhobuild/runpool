// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package architecture

import (
	"strings"
	"testing"
)

const fakeEngine = module + "/internal/engine/enginetest"

// TestNoCommandLinksTheFakeEngine: the fake is for tests alone. An import from
// the product compiles, and a program that is released could then tell of jobs
// that no engine ran.
func TestNoCommandLinksTheFakeEngine(t *testing.T) {
	commands := 0
	for pkg := range importGraph(t) {
		if !strings.HasPrefix(pkg, module+"/cmd/") {
			continue
		}
		commands++
		if deps(t, pkg)[fakeEngine] {
			t.Errorf("%s links %s, which is for tests alone", pkg, fakeEngine)
		}
	}
	if commands == 0 {
		t.Fatal("no command was found, so nothing was asked")
	}
}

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

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// TestEachCredentialAsksForItsOwn, also at one address.
func TestEachCredentialAsksForItsOwn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small), entry(one, "", big))
		w.entries[1].Credential = "token"
		w.fails = func(c call) error {
			if c.credential == "app" {
				return status(401)
			}
			return nil
		}
		w.run(10 * time.Minute)
		w.is(one, "1: big java linux")
	})
}

// TestAnAddressIsAskedOnce for all its entries, in any capitals: GitHub limits how much a
// credential asks.
func TestAnAddressIsAskedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(one, "", small), entry("https://github.com/Octo-Org/One", "", big))
		asked := 0
		w.after = func(c call) {
			if c.what == "target id" {
				asked++
			}
		}
		w.run(time.Minute)
		w.is(one, "1: big java linux", "1: small")
		if asked != 1 {
			t.Errorf("GitHub is asked %d times for its id", asked)
		}
	})
}

// TestWithNoGroupItIsTheDefault, wherever GitHub names it.
func TestWithNoGroupItIsTheDefault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(org, "", small))
		slices.Reverse(w.targets[org].groups)
		w.run(10 * time.Minute)
		w.is(org, "1: small")
	})
}

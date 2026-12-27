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

// TestWithNoGroupItIsTheDefault, wherever GitHub names it.
func TestWithNoGroupItIsTheDefault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, entry(org, "", small))
		slices.Reverse(w.targets[org].groups)
		w.run(10 * time.Minute)
		w.is(org, "1: small")
	})
}

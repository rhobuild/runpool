// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"strings"
	"testing"
)

func TestAnImageIsNamedByItsBytes(t *testing.T) {
	for name, want := range map[string]bool{
		someImage:                              true,
		"localhost:5000/runner:1@" + someImage: true,
		"ghcr.io/acme/runner:latest":           false,
		someImage[:len(someImage)-1]:           false,
		someImage + "0":                        false,
		strings.ToUpper(someImage):             false,
		"a runner@" + someImage:                false,
	} {
		if Pinned(name) != want {
			t.Errorf("Pinned(%q) is %t", name, !want)
		}
	}
}

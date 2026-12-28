// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"os"
	"path/filepath"
	"testing"
)

// TestTheLinksOfThisMachineAreRead: loopback is there, and a link is a bridge if /sys says so and
// only then. One that comes or leaves meanwhile proves nothing.
func TestTheLinksOfThisMachineAreRead(t *testing.T) {
	before, err := Links(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	bridges := map[string]bool{}
	for _, one := range before {
		_, err := os.Stat(filepath.Join("/sys/class/net", one.Name, "bridge"))
		bridges[one.Name] = err == nil
	}
	after, err := Links(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for number, one := range after {
		if before[number].Name == one.Name && (one.Kind == "bridge") != bridges[one.Name] {
			t.Errorf("that %s is a bridge is %t, and it reads %+v", one.Name, bridges[one.Name], one)
		}
	}
	if after[1].Name != "lo" {
		t.Errorf("loopback is not in %v", after)
	}
}

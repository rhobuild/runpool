// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTheLinksOfThisMachineAreRead: loopback is there, a link is a bridge if /sys says so and only
// then, and each has the address that /sys gives it. One that comes, leaves or changes meanwhile
// proves nothing.
func TestTheLinksOfThisMachineAreRead(t *testing.T) {
	before, err := Links(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	bridges, addresses := map[string]bool{}, map[string]string{}
	for _, one := range before {
		_, err := os.Stat(filepath.Join("/sys/class/net", one.Name, "bridge"))
		bridges[one.Name] = err == nil
		if address, err := os.ReadFile(filepath.Join("/sys/class/net", one.Name, "address")); err == nil {
			addresses[one.Name] = strings.TrimSpace(string(address))
		}
	}
	after, err := Links(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for number, one := range after {
		if before[number] == one && ((one.Kind == "bridge") != bridges[one.Name] || one.Hardware != addresses[one.Name]) {
			t.Errorf("that %s is a bridge is %t, its address is %q, and it reads %+v", one.Name, bridges[one.Name], addresses[one.Name], one)
		}
	}
	if after[1].Name != "lo" {
		t.Errorf("loopback is not in %v", after)
	}
}

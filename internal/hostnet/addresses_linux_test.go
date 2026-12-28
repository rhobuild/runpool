// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"net"
	"net/netip"
	"slices"
	"testing"
)

// TestTheAddressesOfThisMachineAreRead: each that the standard library gives is there, and one that
// holds on its link alone names it. One that comes or leaves meanwhile proves nothing.
func TestTheAddressesOfThisMachineAreRead(t *testing.T) {
	before, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	read, err := Addresses(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	after, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range after {
		stayed := slices.ContainsFunc(before, func(former net.Addr) bool { return former.String() == one.String() })
		address := netip.MustParsePrefix(one.String()).Addr()
		given := slices.ContainsFunc(read, func(its netip.Addr) bool {
			return its.WithZone("") == address && (its.Zone() != "") == (its.Is6() && its.IsLinkLocalUnicast())
		})
		if stayed && !given {
			t.Errorf("%s is not among %v", address, read)
		}
	}
}

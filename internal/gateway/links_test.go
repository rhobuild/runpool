// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestTheInterfacesAreFoundByTheirNetworks(t *testing.T) {
	for name, test := range map[string]struct {
		held  map[string][]netip.Prefix
		found Links
	}{
		"each in its network":     {map[string][]netip.Prefix{"lo": ranges("127.0.0.1/8"), "eth0": ranges("10.2.0.7/24"), "eth1": ranges("10.1.0.2/24")}, Links{Job: "eth1", Uplink: "eth0"}},
		"the uplink is not there": {map[string][]netip.Prefix{"eth0": ranges("10.1.0.2/24")}, Links{}},
		"two are in the job's":    {map[string][]netip.Prefix{"eth0": ranges("10.1.0.2/24"), "eth1": ranges("10.2.0.7/24"), "eth2": ranges("10.1.0.3/24")}, Links{}},
	} {
		found, own, err := match(policy(), test.held)
		if whole := test.found != (Links{}); found != test.found || (err == nil) != whole || whole && own.String() != "10.1.0.2" {
			t.Errorf("%s: %+v, %s, %v", name, found, own, err)
		}
	}
}

// TestTheServersThatAreAskedFromInsideAreFound, and one that is asked from the machine needs
// no rule.
func TestTheServersThatAreAskedFromInsideAreFound(t *testing.T) {
	for text, want := range map[string][]netip.Addr{
		"nameserver 127.0.0.11\n":                                    nil,
		"# ExtServers: [10.8.0.1 host(10.8.0.2) fd00::1 10.8.0.3]\n": {netip.MustParseAddr("10.8.0.1"), netip.MustParseAddr("10.8.0.3")},
	} {
		if asked, err := resolvers(strings.NewReader(text)); err != nil || !slices.Equal(asked, want) {
			t.Errorf("of %q it gives %v, %v", text, asked, err)
		}
	}
	if asked, err := resolvers(strings.NewReader("# ExtServers: [10.8.0.1")); err == nil {
		t.Errorf("a list that was cut gives %v", asked)
	}
}

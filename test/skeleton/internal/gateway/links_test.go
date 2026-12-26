// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package gateway

import (
	"bufio"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestTheInterfacesAreFoundByTheirNetworks(t *testing.T) {
	prefixes := func(all ...string) (out []netip.Prefix) {
		for _, one := range all {
			out = append(out, netip.MustParsePrefix(one))
		}
		return out
	}
	for _, test := range []struct {
		name  string
		links map[string][]netip.Prefix
		found Links
	}{
		{"each in its network", map[string][]netip.Prefix{"lo": prefixes("127.0.0.1/8"), "eth0": prefixes("10.1.0.2/24"), "eth1": prefixes("10.2.0.2/24")}, Links{Job: "eth0", Uplink: "eth1"}},
		{"the other way round", map[string][]netip.Prefix{"eth0": prefixes("10.2.0.2/24"), "eth1": prefixes("10.1.0.2/24")}, Links{Job: "eth1", Uplink: "eth0"}},
		{"the job's is not there", map[string][]netip.Prefix{"eth0": prefixes("10.2.0.2/24")}, Links{}},
		{"the uplink is not there", map[string][]netip.Prefix{"eth0": prefixes("10.1.0.2/24")}, Links{}},
		{"two are in the job's", map[string][]netip.Prefix{"eth0": prefixes("10.1.0.2/24"), "eth1": prefixes("10.2.0.2/24"), "eth2": prefixes("10.1.0.3/24")}, Links{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			found, err := match(policy(), test.links)
			if found != test.found || (err == nil) != (test.found != Links{}) {
				t.Errorf("%+v, %v", found, err)
			}
		})
	}
}

func TestTheServersThatAreAskedFromInsideAreFound(t *testing.T) {
	for _, test := range []struct {
		name, text string
		asked      []string
		wrong      bool
	}{
		{"none is named", "nameserver 127.0.0.11\n", nil, false},
		{"one from inside", "nameserver 127.0.0.11\n# ExtServers: [10.8.0.1]\n", []string{"10.8.0.1"}, false},
		{"one from the host", "# ExtServers: [host(127.0.0.53)]\n", nil, false},
		{"several of all kinds", "# ExtServers: [10.8.0.1 host(10.8.0.2) fd00::1 10.8.0.3]\n", []string{"10.8.0.1", "10.8.0.3"}, false},
		{"a list that was cut", "# ExtServers: [10.8.0.1", nil, true},
		{"no address", "# ExtServers: [resolver]\n", nil, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			asked, err := Resolvers(strings.NewReader(test.text))
			var got []string
			for _, one := range asked {
				got = append(got, one.String())
			}
			if !slices.Equal(got, test.asked) || (err != nil) != test.wrong {
				t.Errorf("%q, %v", got, err)
			}
		})
	}
}

func FuzzResolvers(f *testing.F) {
	f.Add("# ExtServers: [10.8.0.1 host(10.8.0.2)]\n")
	f.Add("# ExtServers: [10.8.0.1 resolver]\n")
	f.Add("# ExtServers: [10.8.0.1]\n" + strings.Repeat("x", bufio.MaxScanTokenSize))
	f.Fuzz(func(t *testing.T, text string) {
		asked, err := Resolvers(strings.NewReader(text))
		if err != nil && len(asked) > 0 {
			t.Errorf("%v was read in spite of %v", asked, err)
		}
		for _, one := range asked {
			if !one.Is4() {
				t.Errorf("%s has no rule of IPv4", one)
			}
		}
	})
}

func TestTheGatewayListensOnTheJobsSideAlone(t *testing.T) {
	all, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(all, func(one net.Interface) bool { return one.Flags&net.FlagLoopback != 0 })
	if at < 0 {
		t.Fatal("this machine has no loopback")
	}
	if address, err := own(all[at].Name, netip.MustParsePrefix("127.0.0.0/8")); err != nil || address != "127.0.0.1:53" {
		t.Errorf("%q, %v", address, err)
	}
	if address, err := own(all[at].Name, netip.MustParsePrefix("10.1.0.0/24")); err == nil {
		t.Errorf("%q is in no network of the job", address)
	}
}

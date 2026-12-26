// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"net/netip"
	"slices"
	"testing"
)

func link(name string, addresses ...string) Link {
	one := Link{Name: name}
	for _, address := range addresses {
		one.Addresses = append(one.Addresses, netip.MustParsePrefix(address))
	}
	return one
}

func TestThisMachineIsRead(t *testing.T) {
	links, err := Links()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(links, func(one Link) bool {
		return slices.Contains(one.Addresses, netip.MustParsePrefix("127.0.0.1/8"))
	}) {
		t.Errorf("no link of %v has the loopback", links)
	}
}

func TestWhoeverANeighbourCouldSpeakToIsNamed(t *testing.T) {
	got := Reachable([]Link{link("lo", "127.0.0.1/8", "::1/128"), link("eth0", "10.1.0.4/24", "fd00::4/64"), link("docker0", "172.17.0.1/16")})
	if want := []netip.Addr{netip.MustParseAddr("10.1.0.4"), netip.MustParseAddr("172.17.0.1")}; !slices.Equal(got, want) {
		t.Errorf("%v", got)
	}
}

func TestAnotherReadingIsKnown(t *testing.T) {
	first := []Link{link("eth0", "10.1.0.4/24", "fd00::4/64"), link("lo", "127.0.0.1/8")}
	for _, test := range []struct {
		name   string
		second []Link
		same   bool
	}{
		{"in another order", []Link{link("lo", "127.0.0.1/8"), link("eth0", "fd00::4/64", "10.1.0.4/24")}, true},
		{"a link more", append(slices.Clone(first), link("news")), false},
		{"a link less", first[:1], false},
		{"another address", []Link{link("eth0", "10.1.0.5/24", "fd00::4/64"), link("lo", "127.0.0.1/8")}, false},
		{"another range", []Link{link("eth0", "10.1.0.4/16", "fd00::4/64"), link("lo", "127.0.0.1/8")}, false},
		{"another name", []Link{link("eth1", "10.1.0.4/24", "fd00::4/64"), link("lo", "127.0.0.1/8")}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			Sort(first)
			Sort(test.second)
			if Equal(first, test.second) != test.same {
				t.Errorf("%v", test.second)
			}
		})
	}
}

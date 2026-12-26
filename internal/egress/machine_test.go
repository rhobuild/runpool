// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package egress

import (
	"math/rand/v2"
	"net/netip"
	"slices"
	"testing"
)

func TestTheNetworksOfAMachineAreClosedToo(t *testing.T) {
	networks := ranges("51.15.7.0/25", "51.15.7.9/24", "fd00::1/64", "51.15.7.128/25", "51.15.7.200/24", "9.9.9.9/32")
	engine := ranges("172.17.0.0/16", "52.0.0.0/25", "52.0.0.0/24", "fd01::/64")
	closed := slices.Concat(ranges("0.0.0.0/8", "9.9.9.9/32", "10.0.0.0/8", "51.15.7.0/24", "52.0.0.0/24"), always[2:])
	itself := ranges("51.15.7.0/32", "51.15.7.9/32", "51.15.7.128/32", "51.15.7.200/32", "52.0.0.0/24")
	for _, order := range []string{"one order", "the other"} {
		m := Machine{Networks: networks, Engine: engine}
		if got := m.Reach(nil, nil); !slices.Equal(got.Closed, closed) || len(got.Denied) > 0 {
			t.Errorf("in %s closed are %s and denied %s", order, got.Closed, got.Denied)
		}
		if got := m.Reach(nil, ranges("48.0.0.0/5")); !slices.Equal(got.Closed, closed) || !slices.Equal(got.Denied, itself) {
			t.Errorf("in %s, with an allowance around them, closed are %s and denied %s", order, got.Closed, got.Denied)
		}
		slices.Reverse(networks)
		slices.Reverse(engine)
	}
}

// TestAnAllowanceOfIPv6IsRefused, and does not stop the program that asks.
func TestAnAllowanceOfIPv6IsRefused(t *testing.T) {
	reach := Machine{Engine: ranges("fd00::/64")}.Reach(nil, ranges("fd00::/8", "fd00::1/128"))
	if reach.Check() == nil || len(reach.Denied) > 0 {
		t.Errorf("it is taken, and denied are %s", reach.Denied)
	}
}

func TestAnAllowanceOpensTheMachineOnlyByItsName(t *testing.T) {
	m := Machine{Networks: ranges("192.168.1.7/24", "172.17.0.1/16", "51.15.7.9/24"), Engine: ranges("172.17.0.0/16", "172.18.0.0/16")}
	for name, test := range map[string]struct {
		allowed      []netip.Prefix
		open, closed []string
	}{
		"nothing":                   {nil, nil, []string{"192.168.1.7", "192.168.1.20", "172.17.0.1", "172.17.0.5", "51.15.7.9", "51.15.7.20"}},
		"the office":                {ranges("192.168.1.0/24"), []string{"192.168.1.6", "192.168.1.8", "192.168.1.20"}, []string{"192.168.1.7"}},
		"more than the office":      {ranges("192.168.0.0/16"), []string{"192.168.1.20", "192.168.2.7"}, []string{"192.168.1.7"}},
		"the machine by its name":   {ranges("192.168.1.7/32"), []string{"192.168.1.7"}, []string{"192.168.1.6"}},
		"both":                      {ranges("192.168.1.0/24", "192.168.1.7/32"), []string{"192.168.1.7", "192.168.1.20"}, nil},
		"a container":               {ranges("172.17.0.5/32"), []string{"172.17.0.5"}, []string{"172.17.0.1", "172.17.0.6"}},
		"a network of the engine":   {ranges("172.17.0.0/16"), []string{"172.17.0.5"}, []string{"172.17.0.1", "172.18.0.5"}},
		"all of them":               {ranges("172.16.0.0/12"), []string{"172.19.0.5"}, []string{"172.17.0.1", "172.17.0.5", "172.18.0.5"}},
		"all, and a container":      {ranges("172.16.0.0/12", "172.18.0.5/32"), []string{"172.18.0.5"}, []string{"172.17.0.5", "172.18.0.4", "172.18.0.6", "172.18.255.255"}},
		"its public network, wider": {ranges("51.15.0.0/16"), []string{"51.15.7.20"}, []string{"51.15.7.9"}},
	} {
		t.Run(name, func(t *testing.T) {
			reach := m.Reach(ranges("51.16.0.0/16"), test.allowed)
			if err := reach.Check(); err != nil {
				t.Error(err)
			}
			for _, address := range append(test.closed, "51.16.0.1") {
				if reach.Allows(netip.MustParseAddr(address)) {
					t.Errorf("%s is open", address)
				}
			}
			for _, address := range test.open {
				if !reach.Allows(netip.MustParseAddr(address)) {
					t.Errorf("%s is closed", address)
				}
			}
		})
	}
}

// TestTheMachineIsClosedWhateverIsAllowed, over machines and allowances that are drawn: an
// address of its own is open only when an allowance that lies in that range holds it.
func TestTheMachineIsClosedWhateverIsAllowed(t *testing.T) {
	draw := rand.New(rand.NewPCG(19, 1)) //nolint:gosec // the same ones each time
	address := func() netip.Addr {
		return netip.AddrFrom4([4]byte{[]byte{10, 51}[draw.IntN(2)], byte(draw.IntN(2)), byte(draw.IntN(2)), byte(draw.IntN(8))})
	}
	some := func(most int, sizes ...int) (all []netip.Prefix) {
		for range draw.IntN(most + 1) {
			all = append(all, netip.PrefixFrom(address(), sizes[draw.IntN(len(sizes))]))
		}
		return all
	}
	seen := map[bool]int{}
	for range 2000 {
		m := Machine{Networks: some(2, 16, 24, 29), Engine: tidy(some(3, 16, 24, 29, 32))}
		allowed := tidy(some(4, 8, 15, 16, 23, 24, 30, 31, 32))
		reach := m.Reach(nil, allowed)
		if err := reach.Check(); err != nil {
			t.Fatalf("%+v with %s allowed: %v", m, allowed, err)
		}
		for _, itself := range slices.Concat(m.Engine, m.addresses()) {
			for range 8 {
				one := address()
				if !itself.Contains(one) {
					continue
				}
				named := slices.ContainsFunc(allowed, func(by netip.Prefix) bool { return by.Bits() >= itself.Bits() && by.Contains(one) })
				if open := reach.Allows(one); open && !named {
					t.Fatalf("%+v with %s allowed opens %s, which is of %s", m, allowed, one, itself)
				}
				seen[named]++
			}
		}
	}
	if seen[true] == 0 || seen[false] == 0 {
		t.Errorf("what was drawn shows little: %v", seen)
	}
}

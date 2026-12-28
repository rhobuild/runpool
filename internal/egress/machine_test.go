// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package egress

import (
	"math/rand/v2"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// machine is one with an office, a network on the internet, a carrier's, a route to what its
// cloud serves, and an engine with two networks.
func machine(open bool) Machine {
	return Machine{
		Own:      ranges("127.0.0.0/8", "192.168.1.7/32", "192.168.1.255/32", "172.17.0.1/32", "51.15.7.9/32", "10.66.0.0/24"),
		Networks: ranges("127.0.0.0/8", "192.168.1.0/24", "172.17.0.0/16", "51.15.7.0/24", "100.64.7.0/24", "169.254.169.254/32"),
		Engine:   ranges("172.17.0.0/16", "172.18.0.0/16"),
		Open:     open,
	}
}

func (m Machine) reach(t *testing.T, denied, allowed []netip.Prefix) Reach {
	t.Helper()
	reach, err := m.Reach(denied, allowed)
	if err == nil {
		err = reach.Check()
	}
	if err != nil {
		t.Fatalf("%+v with %s allowed: %v", m, allowed, err)
	}
	return reach
}

func (r Reach) judge(t *testing.T, open bool, addresses ...string) {
	t.Helper()
	for _, address := range addresses {
		if r.Allows(netip.MustParseAddr(address)) != open {
			t.Errorf("that a job reaches %s is %t", address, !open)
		}
	}
}

func TestTheNetworksOfAMachineAreClosedToo(t *testing.T) {
	own := ranges("51.15.7.9/32", "fd00::1/128", "51.15.7.200/32", "9.9.9.9/32", "51.15.7.255/32")
	networks := ranges("51.15.7.0/25", "51.15.7.9/24", "fd00::1/64", "51.15.7.128/25", "9.9.9.9/32")
	engine := ranges("172.17.0.0/16", "52.0.0.0/25", "52.0.0.0/24", "fd01::/64")
	closed := slices.Concat(ranges("0.0.0.0/8", "9.9.9.9/32", "10.0.0.0/8", "51.15.7.0/24", "52.0.0.0/24"), always[2:])
	itself := ranges("51.15.7.9/32", "51.15.7.200/32", "51.15.7.255/32", "52.0.0.0/24")
	for _, order := range []string{"one order", "the other"} {
		m := Machine{Own: own, Networks: networks, Engine: engine}
		if got := m.reach(t, nil, nil); !slices.Equal(got.Closed, closed) || len(got.Denied) > 0 {
			t.Errorf("in %s closed are %s and denied %s", order, got.Closed, got.Denied)
		}
		if got := m.reach(t, nil, ranges("48.0.0.0/5")); !slices.Equal(got.Closed, closed) || !slices.Equal(got.Denied, itself) {
			t.Errorf("in %s, with an allowance around them, closed are %s and denied %s", order, got.Closed, got.Denied)
		}
		slices.Reverse(own)
		slices.Reverse(networks)
		slices.Reverse(engine)
	}
}

// TestPrivateNetworksAreOpenWhereTheOperatorSaysSo, and nothing else is: not what the
// machine is itself, nor its engine, nor a special range, nor what he denies.
func TestPrivateNetworksAreOpenWhereTheOperatorSaysSo(t *testing.T) {
	private := []string{"10.1.2.3", "172.16.0.1", "172.31.255.255", "192.168.0.1", "192.168.1.20", "51.15.7.20"}
	shut := []string{
		"192.168.1.7", "192.168.1.255", "51.15.7.9", "10.66.0.1", // the machine
		"172.17.0.1", "172.17.0.5", "172.18.0.2", "172.18.255.255", // its engine, and other jobs
		"169.254.169.254", "169.254.170.2", "169.254.0.1", "168.63.129.16", // its cloud
		"100.64.0.1", "100.64.7.9", "100.127.255.255", // a carrier's, one of them a network of the machine
		"0.0.0.0", "127.0.0.1", "127.0.0.11", "224.0.0.251", "240.0.0.1", "255.255.255.255",
		"192.0.0.192", "192.0.2.1", "192.88.99.1", "198.18.0.1", "198.51.100.1", "203.0.113.1",
		"10.9.0.1", "8.8.8.8", // denied
		"fd00::1", "fe80::1", "::1",
	}
	denied := ranges("10.9.0.0/16", "8.8.8.8/32")
	for _, open := range []bool{false, true} {
		reach := machine(open).reach(t, denied, nil)
		reach.judge(t, open, private...)
		reach.judge(t, false, shut...)
		reach.judge(t, true, "1.1.1.1", "8.8.8.9", "51.15.8.1", "172.32.0.1")
	}
}

// TestAMachineThatNobodyReadHasNoReach, whichever of its lists cannot be true, and the error
// names it. With private networks open, whatever is missing in one would be open.
func TestAMachineThatNobodyReadHasNoReach(t *testing.T) {
	for list, of := range map[string]func(*Machine) *[]netip.Prefix{
		"what the machine takes for itself": func(m *Machine) *[]netip.Prefix { return &m.Own },
		"the networks of the machine":       func(m *Machine) *[]netip.Prefix { return &m.Networks },
		"the networks of its engine":        func(m *Machine) *[]netip.Prefix { return &m.Engine },
	} {
		for has, ranges := range map[string][]netip.Prefix{
			"nothing":                         nil,
			"IPv6 alone":                      ranges("::1/128", "fd00::1/128"),
			"an entry that is no range":       append(ranges("192.168.1.8/32"), netip.Prefix{}),
			"an address of IPv4 in IPv6 form": ranges("192.168.1.8/32", "::ffff:192.168.1.7/128"),
			"every address":                   ranges("192.168.1.8/32", "0.0.0.0/0"),
		} {
			for _, open := range []bool{false, true} {
				m := machine(open)
				*of(&m) = ranges
				if reach, err := m.Reach(nil, nil); err == nil || !strings.Contains(err.Error(), list) || reach.Check() == nil {
					t.Errorf("with %s in the list of %s, open is %t, it gives %+v, %v", has, list, open, reach, err)
				}
			}
		}
	}
}

// TestNoProfileChangesWhatAnotherWasGiven: every one is asked for with the same list of what
// the operator denies.
func TestNoProfileChangesWhatAnotherWasGiven(t *testing.T) {
	denied := slices.Grow(ranges("10.9.0.0/16"), 8)
	first := machine(true).reach(t, denied, ranges("192.168.0.0/16"))
	given := slices.Clone(first.Denied)
	machine(true).reach(t, denied, ranges("10.66.0.0/16"))
	if !slices.Equal(first.Denied, given) {
		t.Errorf("one was denied %s, and once another was asked for, %s", given, first.Denied)
	}
}

// TestAnAllowanceOfIPv6IsRefused, and does not stop the program that asks.
func TestAnAllowanceOfIPv6IsRefused(t *testing.T) {
	m := machine(false)
	m.Own, m.Engine = append(m.Own, ranges("fd00::1/128")...), append(m.Engine, ranges("fd00::/64")...)
	reach, err := m.Reach(nil, ranges("fd00::/8", "fd00::1/128"))
	if err != nil || reach.Check() == nil || len(reach.Denied) > 0 {
		t.Errorf("it is taken with %v, and denied are %s", err, reach.Denied)
	}
}

func TestAnAllowanceOpensTheMachineOnlyByItsName(t *testing.T) {
	for name, test := range map[string]struct {
		allowed      []netip.Prefix
		open, closed []string
	}{
		"nothing":                   {nil, nil, []string{"192.168.1.7", "172.17.0.1", "172.17.0.5", "51.15.7.9"}},
		"the office":                {ranges("192.168.1.0/24"), []string{"192.168.1.6", "192.168.1.8", "192.168.1.20"}, []string{"192.168.1.7", "192.168.1.255"}},
		"more than the office":      {ranges("192.168.0.0/16"), []string{"192.168.1.20", "192.168.2.7"}, []string{"192.168.1.7"}},
		"the machine by its name":   {ranges("192.168.1.7/32"), []string{"192.168.1.7"}, []string{"192.168.1.255"}},
		"both":                      {ranges("192.168.1.0/24", "192.168.1.7/32"), []string{"192.168.1.7", "192.168.1.20"}, nil},
		"a container":               {ranges("172.17.0.5/32"), []string{"172.17.0.5"}, []string{"172.17.0.1", "172.17.0.6"}},
		"a network of the engine":   {ranges("172.17.0.0/16"), []string{"172.17.0.5"}, []string{"172.17.0.1", "172.18.0.5"}},
		"all of them":               {ranges("172.16.0.0/12"), []string{"172.19.0.5"}, []string{"172.17.0.1", "172.17.0.5", "172.18.0.5"}},
		"all, and a container":      {ranges("172.16.0.0/12", "172.18.0.5/32"), []string{"172.18.0.5"}, []string{"172.17.0.5", "172.18.0.4", "172.18.0.6", "172.18.255.255"}},
		"its public network, wider": {ranges("51.15.0.0/16"), []string{"51.15.7.20"}, []string{"51.15.7.9"}},
		"a range that it answers":   {ranges("10.66.0.0/24"), []string{"10.66.0.9"}, nil},
		"more than that range":      {ranges("10.66.0.0/16"), []string{"10.66.1.9"}, []string{"10.66.0.9"}},
		"what holds a cloud":        {ranges("100.64.0.0/10"), []string{"100.64.0.1", "100.64.7.9"}, []string{"100.100.100.200"}},
		"the cloud by its name":     {ranges("100.100.100.200/32", "169.254.169.254/32"), []string{"100.100.100.200", "169.254.169.254"}, []string{"169.254.169.253"}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, open := range []bool{false, true} {
				reach := machine(open).reach(t, ranges("51.16.0.0/16"), test.allowed)
				reach.judge(t, true, test.open...)
				reach.judge(t, false, append(test.closed, "51.16.0.1")...)
			}
		})
	}
}

// TestTheMachineIsClosedWhateverIsAllowed, over machines and allowances that are drawn: an
// address of its own is open only when an allowance that lies in that range holds it, also
// where private networks are open. That opens every other address, and no job loses one.
func TestTheMachineIsClosedWhateverIsAllowed(t *testing.T) {
	draw := rand.New(rand.NewPCG(19, 1)) //nolint:gosec // the same ones each time
	address := func() netip.Addr {
		return netip.AddrFrom4([4]byte{[]byte{10, 51}[draw.IntN(2)], byte(draw.IntN(2)), byte(draw.IntN(2)), byte(draw.IntN(8))})
	}
	some := func(least, most int, sizes ...int) (all []netip.Prefix) {
		for range least + draw.IntN(most-least+1) {
			all = append(all, netip.PrefixFrom(address(), sizes[draw.IntN(len(sizes))]).Masked())
		}
		return all
	}
	type shown struct{ itself, open, opened bool }
	seen := map[shown]int{}
	for range 2000 {
		m := Machine{Own: some(1, 3, 30, 32), Networks: some(1, 2, 16, 24, 29), Engine: some(1, 3, 16, 24, 29, 32)}
		allowed := some(0, 4, 8, 15, 16, 23, 24, 30, 31, 32)
		shut := m.reach(t, nil, allowed)
		m.Open = true
		opened := m.reach(t, nil, allowed)
		itself, around := slices.Concat(m.Own, m.Engine), slices.Concat(private, m.Networks)
		for range 24 {
			one := address()
			want := shown{open: holds(allowed, one) || !holds(around, one), opened: true}
			if holds(itself, one) {
				named := !slices.ContainsFunc(itself, func(of netip.Prefix) bool {
					return of.Contains(one) && !slices.ContainsFunc(allowed, func(by netip.Prefix) bool { return by.Bits() >= of.Bits() && by.Contains(one) })
				})
				want = shown{itself: true, open: named, opened: named}
			}
			if got := (shown{want.itself, shut.Allows(one), opened.Allows(one)}); got != want {
				t.Fatalf("%+v with %s allowed: of %s it says %+v, and not %+v", m, allowed, one, got, want)
			}
			seen[want]++
		}
	}
	if len(seen) != 4 {
		t.Errorf("what was drawn shows little: %v", seen)
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package egress

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// machine is one with an office, a network on the internet, a carrier's, a route to what its
// cloud serves, and an engine with two networks.
func machine(open bool) Machine {
	return Machine{
		Own:      ranges("127.0.0.0/8", "192.168.1.7/32", "192.168.1.255/32", "172.17.0.1/32", "51.15.7.9/32", "fd00::1/128"),
		Networks: ranges("127.0.0.0/8", "192.168.1.7/24", "172.17.0.0/16", "51.15.7.0/24", "100.64.7.0/24", "169.254.169.254/32"),
		Engine:   ranges("172.17.0.0/16", "172.18.0.0/16"),
		Open:     open,
	}
}

func (m Machine) judge(t *testing.T, denied, allowed []netip.Prefix, want bool, addresses ...string) {
	t.Helper()
	reach, err := m.Reach(denied, allowed)
	if err == nil {
		err = reach.Check()
	}
	if err != nil {
		t.Fatalf("with %s allowed: %v", allowed, err)
	}
	for _, address := range addresses {
		if reach.Allows(netip.MustParseAddr(address)) != want {
			t.Errorf("with %s allowed, and private networks open %t, that a job reaches %s is %t", allowed, m.Open, address, !want)
		}
	}
}

// TestPrivateNetworksAreOpenWhereTheOperatorSaysSo, and nothing else is.
func TestPrivateNetworksAreOpenWhereTheOperatorSaysSo(t *testing.T) {
	denied := ranges("10.9.0.0/16", "8.8.8.8/32")
	for _, open := range []bool{false, true} {
		m := machine(open)
		m.judge(t, denied, nil, open, "10.1.2.3", "172.31.255.255", "192.168.0.1", "192.168.1.20", "51.15.7.20")
		m.judge(t, denied, nil, false,
			"192.168.1.7", "192.168.1.255", "51.15.7.9", // the machine
			"172.17.0.1", "172.17.0.5", "172.18.0.2", // its engine, and other jobs
			"169.254.169.254", "169.254.170.2", "168.63.129.16", "192.0.0.192", // its cloud
			"100.64.7.9", "100.127.255.255", // a carrier's, one of them a network of the machine
			"0.0.0.0", "127.0.0.1", "239.255.255.250", "240.0.0.1", "255.255.255.255", "192.0.0.1", "192.0.2.1", "192.88.99.1", "198.19.255.255", "198.51.100.1", "203.0.113.1",
			"10.9.0.1", "8.8.8.8", // denied
			"fd00::1")
		m.judge(t, denied, nil, true, "1.1.1.1", "8.8.8.9", "51.15.8.1", "172.32.0.1")
	}
}

// TestAnAllowanceOpensTheMachineOnlyByItsName, also where private networks are open.
func TestAnAllowanceOpensTheMachineOnlyByItsName(t *testing.T) {
	for name, test := range map[string]struct {
		allowed      []netip.Prefix
		open, closed []string
	}{
		"the office":              {ranges("192.168.1.0/24"), []string{"192.168.1.6", "192.168.1.20"}, []string{"192.168.1.7", "192.168.1.255"}},
		"the machine by its name": {ranges("192.168.1.0/24", "192.168.1.7/32"), []string{"192.168.1.7", "192.168.1.20"}, []string{"192.168.1.255"}},
		"a container":             {ranges("172.17.0.5/32"), []string{"172.17.0.5"}, []string{"172.17.0.1", "172.17.0.6"}},
		"a network of the engine": {ranges("172.17.0.0/16"), []string{"172.17.0.5"}, []string{"172.17.0.1", "172.18.0.5"}},
		"all of them, and a container": {ranges("172.16.0.0/12", "172.18.0.5/32"), []string{"172.19.0.5", "172.18.0.5"},
			[]string{"172.17.0.1", "172.17.0.5", "172.18.0.4", "172.18.0.6", "172.18.255.255"}},
		"its public network, wider": {ranges("51.15.0.0/16"), []string{"51.15.7.20"}, []string{"51.15.7.9"}},
		"what holds a cloud": {ranges("100.64.0.0/10", "192.0.0.0/24"), []string{"100.64.0.1", "100.64.7.9", "192.0.0.1"},
			[]string{"100.100.100.200", "100.96.0.96", "100.80.80.80", "192.0.0.192"}},
		"the cloud by its name": {ranges("100.100.100.200/32", "169.254.169.254/32"), []string{"100.100.100.200", "169.254.169.254"}, []string{"169.254.169.253"}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, open := range []bool{false, true} {
				machine(open).judge(t, ranges("51.16.0.0/16"), test.allowed, true, test.open...)
				machine(open).judge(t, ranges("51.16.0.0/16"), test.allowed, false, append(test.closed, "51.16.0.1")...)
			}
		})
	}
}

// TestAMachineHasOneReach, in whatever order its lists come, since each gateway is told of one that
// changes. That of the next profile, with the same denials, leaves it as it was.
func TestAMachineHasOneReach(t *testing.T) {
	m, turned := machine(false), machine(false)
	slices.Reverse(turned.Own)
	slices.Reverse(turned.Networks)
	slices.Reverse(turned.Engine)
	denied := slices.Grow(ranges("10.9.0.0/16"), 9)
	one, err := m.Reach(denied, ranges("172.16.0.0/12"))
	_, failed := m.Reach(denied, ranges("192.168.0.0/16"))
	other, wrong := turned.Reach(ranges("10.9.0.0/16"), ranges("172.16.0.0/12"))
	if errors.Join(err, failed, wrong) != nil || !slices.Equal(one.Closed, other.Closed) || !slices.Equal(one.Denied, other.Denied) {
		t.Errorf("it is %+v, %v, and with its lists turned %+v, %v", one, err, other, wrong)
	}
}

// TestAMachineThatNobodyReadHasNoReach, and the error names the list that cannot be true. With private
// networks open, whatever is missing in one would be open.
func TestAMachineThatNobodyReadHasNoReach(t *testing.T) {
	for list, of := range map[string]func(*Machine) *[]netip.Prefix{
		"what the machine takes for itself": func(m *Machine) *[]netip.Prefix { return &m.Own },
		"the networks of the machine":       func(m *Machine) *[]netip.Prefix { return &m.Networks },
		"the networks of its engine":        func(m *Machine) *[]netip.Prefix { return &m.Engine },
	} {
		for _, has := range [][]netip.Prefix{
			nil, ranges("fd00::1/128"), append(ranges("192.168.1.8/32"), netip.Prefix{}),
			ranges("192.168.1.8/32", "::ffff:192.168.1.7/128"), ranges("192.168.1.8/32", "0.0.0.0/0"),
		} {
			m := machine(true)
			*of(&m) = has
			if reach, err := m.Reach(nil, nil); err == nil || !strings.Contains(err.Error(), list) || reach.Check() == nil {
				t.Errorf("with %s in the list of %s it gives %+v, %v", has, list, reach, err)
			}
		}
	}
}

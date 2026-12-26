// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package egress

import (
	"cmp"
	"net/netip"
	"slices"
)

// Machine is what a machine is on, as it is now. Ranges of IPv6 are passed over.
type Machine struct {
	// Networks are those of the machine, each as its own address in it, such as 10.0.0.7/24.
	Networks []netip.Prefix
	// Engine are the ranges of the networks of its container engine.
	Engine []netip.Prefix
}

// Reach gives what a job may reach on this machine. Its networks are closed as the private
// ones are, so an allowance opens a neighbour of it. The machine itself is another matter:
// its own addresses and the networks of its engine stay closed under an allowance that is
// broader, since whoever allows an office does not mean the machine that runs its jobs. An
// allowance opens of them what it names.
//
// The same networks always give the same reach, whatever their order.
func (m Machine) Reach(denied, allowed []netip.Prefix) Reach {
	var itself []netip.Prefix
	for _, one := range slices.Concat(m.Engine, m.addresses()) {
		if one.Addr().Is4() && slices.ContainsFunc(allowed, func(by netip.Prefix) bool { return broader(by, one) }) {
			itself = append(itself, without(one, allowed)...)
		}
	}
	return Reach{
		Denied: slices.Concat(denied, tidy(itself)), Allowed: allowed,
		Closed: tidy(slices.Concat(always, m.Networks, m.Engine)),
	}
}

func (m Machine) addresses() (own []netip.Prefix) {
	for _, one := range m.Networks {
		own = append(own, netip.PrefixFrom(one.Addr(), one.Addr().BitLen()))
	}
	return own
}

// without gives what is left of a range once the allowances that lie in it are out.
func without(one netip.Prefix, allowed []netip.Prefix) []netip.Prefix {
	switch {
	case slices.Contains(allowed, one):
		return nil
	case !slices.ContainsFunc(allowed, func(by netip.Prefix) bool { return broader(one, by) }):
		return []netip.Prefix{one}
	}
	low, bits := one.Addr().As4(), one.Bits()
	high := low
	high[bits/8] |= 0x80 >> (bits % 8)
	return append(without(netip.PrefixFrom(netip.AddrFrom4(low), bits+1), allowed), without(netip.PrefixFrom(netip.AddrFrom4(high), bits+1), allowed)...)
}

// tidy gives the ranges of IPv4 in the order of their addresses, with none inside another.
func tidy(ranges []netip.Prefix) []netip.Prefix {
	var all, kept []netip.Prefix
	for _, one := range ranges {
		if one.Addr().Is4() {
			all = append(all, one.Masked())
		}
	}
	slices.SortFunc(all, func(a, b netip.Prefix) int {
		return cmp.Or(a.Addr().Compare(b.Addr()), cmp.Compare(a.Bits(), b.Bits()))
	})
	for _, one := range all {
		if !covers(kept, one).IsValid() {
			kept = append(kept, one)
		}
	}
	return kept
}

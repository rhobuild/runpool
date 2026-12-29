// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package egress

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
)

// Machine is what a machine is and what it is on, as it is now. Ranges of IPv6 are passed
// over.
type Machine struct {
	// Own is what the machine takes for itself: its addresses, the broadcast ones of its
	// networks, and whatever else it is told to.
	Own []netip.Prefix
	// Networks are those that it is on.
	Networks []netip.Prefix
	// Engine are the ranges of the networks of its container engine.
	Engine []netip.Prefix
	// Open says that the operator leaves private networks open to every job.
	Open bool
}

// Reach gives what a job may reach on this machine. Its networks are closed as the private
// ranges are, so an allowance opens a neighbour of it, and Open opens both. A special range
// stays closed under Open, also where the machine has a network in it, since a route to what
// its cloud serves reads as one.
//
// The machine itself is another matter: what it takes for itself, the networks of its engine
// and the addresses by which clouds serve their machines stay closed under Open and under an
// allowance that is broader, since whoever opens an office does not mean the machine that
// runs its jobs. An allowance opens of them what it names.
//
// The same machine always gives the same reach, in whatever order its lists come. A list that
// cannot be whole is an error, and never a reach with less closed.
func (m Machine) Reach(denied, allowed []netip.Prefix) (Reach, error) {
	own, noOwn := known("what the machine takes for itself", m.Own)
	networks, noNetworks := known("the networks of the machine", m.Networks)
	engine, noEngine := known("the networks of its engine", m.Engine)
	if err := errors.Join(noOwn, noNetworks, noEngine); err != nil {
		return Reach{}, err
	}
	itself := slices.Concat(own, engine, clouds)
	var unnamed []netip.Prefix
	for _, one := range itself {
		if Covers(allowed, one).IsValid() {
			unnamed = append(unnamed, without(one, allowed)...)
		}
	}
	closed := slices.Concat(special, itself)
	if !m.Open {
		closed = slices.Concat(closed, private, networks)
	}
	return Reach{Denied: slices.Concat(denied, tidy(unnamed)), Allowed: allowed, Closed: tidy(closed)}, nil
}

// known gives the ranges of IPv4 in a list of the machine, each from its first address on.
// No machine has a list with none, and an entry that is no range stood for one that would
// be left open, so both are errors.
func known(list string, ranges []netip.Prefix) (all []netip.Prefix, err error) {
	for _, one := range ranges {
		if one.IsValid() && one.Addr().Is6() && !one.Addr().Is4In6() {
			continue
		}
		if err := CheckRange(one.Masked()); err != nil {
			return nil, fmt.Errorf("the list of %s: %w", list, err)
		}
		all = append(all, one.Masked())
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("the list of %s has no range of IPv4, so what to close is not known", list)
	}
	return all, nil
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

// tidy gives ranges of IPv4 in the order of their addresses, with none inside another. In that
// order only the last one kept may hold the next, so the time grows with the ranges and not
// with their square.
func tidy(ranges []netip.Prefix) (kept []netip.Prefix) {
	for _, one := range slices.SortedFunc(slices.Values(ranges), netip.Prefix.Compare) {
		if last := kept[max(0, len(kept)-1):]; !Covers(last, one).IsValid() {
			kept = append(kept, one)
		}
	}
	return kept
}

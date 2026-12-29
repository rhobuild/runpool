// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package egress says what a job may reach, as pure code, for the gateway of a job and for
// the configuration of an operator. Nothing that ships asks it yet.
package egress

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
)

// Reach is what is said of the addresses that a job asks for. Everything is of IPv4: a job
// has no IPv6.
type Reach struct {
	// Denied are ranges that no allowance opens: those that the operator refuses to every
	// job, and what an allowance would open of the machine itself without naming it.
	Denied []netip.Prefix `json:"denied,omitempty"`
	// Allowed are what the profile of the job opens in the ranges that are closed.
	Allowed []netip.Prefix `json:"allowed,omitempty"`
	// Closed are the ranges that no job reaches unless its profile allows it.
	Closed []netip.Prefix `json:"closed"`
}

// Allows reports whether a job may reach an address.
func (r Reach) Allows(address netip.Addr) bool {
	switch {
	case !address.Is4() || holds(r.Denied, address):
		return false
	case holds(r.Allowed, address):
		return true
	}
	return !holds(r.Closed, address)
}

func holds(ranges []netip.Prefix, address netip.Addr) bool {
	return slices.ContainsFunc(ranges, func(one netip.Prefix) bool { return one.Contains(address) })
}

// Check says what is wrong with a reach as a whole. What closes nothing is an error: it is
// what a list that nobody filled looks like.
func (r Reach) Check() error {
	if len(r.Closed) == 0 {
		return errors.New("it closes nothing")
	}
	for _, one := range slices.Concat(r.Denied, r.Allowed, r.Closed) {
		if err := CheckRange(one); err != nil {
			return err
		}
	}
	for _, one := range r.Allowed {
		if err := CheckAllowance(one, r.Denied); err != nil {
			return err
		}
	}
	return nil
}

// CheckRange says what is wrong with a range, wherever it stands.
func CheckRange(one netip.Prefix) error {
	switch {
	case !one.Addr().Is4():
		return fmt.Errorf("%s is no range of IPv4, and a job has no other", one)
	case one.Bits() == 0:
		return fmt.Errorf("%s is every address, and a range names some of them", one)
	case one != one.Masked():
		return fmt.Errorf("%s does not begin with its first address, which is %s", one, one.Masked())
	}
	return nil
}

// CheckAllowance says why a range cannot be allowed. An allowance is for what somebody
// names, so one that opens more than its author can have meant is refused.
func CheckAllowance(one netip.Prefix, denied []netip.Prefix) error {
	if by := Covers(nowhere, one); by.IsValid() {
		return fmt.Errorf("%s cannot be allowed: no connection reaches %s", one, by)
	}
	if by := Covers(denied, one); by.IsValid() {
		return fmt.Errorf("%s cannot be allowed: %s is denied, and that wins", one, by)
	}
	if one.Overlaps(linkLocal) && !one.IsSingleIP() {
		return fmt.Errorf("%s cannot be allowed: a machine in a cloud has its own credentials in %s, so one address of it at a time is allowed", one, linkLocal)
	}
	for _, closed := range always {
		if broader(one, closed) {
			return fmt.Errorf("%s cannot be allowed: it would open the whole of %s with it", one, closed)
		}
	}
	return nil
}

// Covers gives the range that holds the whole of one, and none if there is none.
func Covers(ranges []netip.Prefix, one netip.Prefix) netip.Prefix {
	for _, by := range ranges {
		if by.Bits() <= one.Bits() && by.Contains(one.Addr()) {
			return by
		}
	}
	return netip.Prefix{}
}

// broader reports whether a range holds the whole of another one and more.
func broader(one, than netip.Prefix) bool {
	return one.Bits() < than.Bits() && one.Contains(than.Addr())
}

// Without gives what is left of a range once some others are out of it, in the order of its addresses.
func Without(one netip.Prefix, others []netip.Prefix) []netip.Prefix {
	if slices.ContainsFunc(others, func(by netip.Prefix) bool { return broader(by, one) }) {
		return nil
	}
	return without(one, others)
}

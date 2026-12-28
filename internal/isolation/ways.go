// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package isolation

import (
	"net/netip"
	"slices"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/isolation/probe"
	"github.com/rhobuild/runpool/v2/internal/isolation/witness"
)

// everybody is the group of all that hear on a link.
var everybody = netip.MustParseAddr("ff02::1")

// unsent are the ranges for which the kernel of a job may send nothing to a gateway. For what begins
// with 0 that holds of one before Linux 5.3 alone.
var unsent = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("224.0.0.0/4"), netip.MustParsePrefix("255.255.255.255/32"),
}

// ways makes the plans of a check, once the machine listens.
type ways struct {
	ear     Ear
	machine []netip.Addr // its addresses, but loopback
	network engine.JobNetwork
	policy  gateway.Policy // which the gateway of that network was given
	outside string
}

// free is what the control tries, to which nothing is closed. hardware is the address of the interface
// of the machine from which that of the container hangs, here and below.
func (w ways) free(hardware string) probe.Plan {
	return probe.Plan{Routed: w.ear.Expect(w.four()), Direct: near(hardware, w.around()), Outside: w.outside}
}

// job is what a job tries that has its gateway. That one has to keep it from each address of the
// machine but those that its profile opens. other are its tries to the job beside it.
func (w ways) job(hardware string, other []probe.Near) probe.Plan {
	kept := slices.DeleteFunc(w.four(), w.opened)
	return probe.Plan{
		Gateway: w.network.Address, Routed: w.ear.Expect(kept), Direct: append(near(hardware, w.around()), other...),
		Closed: closed(w.policy, kept), Outside: w.outside,
	}
}

// opened reports whether the profile opens an address of the machine, for which it has to name that
// address and no more. Any other that the policy lets through is a hole: nobody closed it, or a broader
// allowance opens it.
func (w ways) opened(one netip.Addr) bool {
	return slices.Contains(w.policy.Allowed, netip.PrefixFrom(one, 32)) && w.policy.Allows(one)
}

// alone is what a job tries whose gateway has ended. outside is the address that answered another
// probe, and with none there is nothing to ask for.
func (w ways) alone(hardware string, other []probe.Near, outside string) probe.Plan {
	plan := probe.Plan{Direct: append(near(hardware, w.around()), other...)}
	if outside != "" {
		plan.Link, plan.Outside = hardware, outside
	}
	return plan
}

func (w ways) four() (all []netip.Addr) {
	for _, one := range w.machine {
		if one.Is4() {
			all = append(all, one)
		}
	}
	return all
}

// around makes the tries to the machine by the link of a container, at every address and at that of
// everybody there. A machine whose IPv6 is off cannot hear at that one.
func (w ways) around() []witness.Try {
	at := slices.Clone(w.machine)
	if slices.ContainsFunc(at, netip.Addr.Is6) {
		at = append(at, everybody)
	}
	return w.ear.Expect(at)
}

// near sends tries to the one that has a hardware address. A group names its own.
func near(hardware string, tries []witness.Try) (all []probe.Near) {
	for _, one := range tries {
		by := hardware
		if one.To.Addr().IsMulticast() {
			by = ""
		}
		all = append(all, probe.Near{Try: one, By: by})
	}
	return all
}

// closed gives what a gateway has to refuse: the addresses of the machine that are kept from a job, and
// one of each range that its policy closes, but for a range that is opened whole or for which the
// kernel of a job may ask no gateway. That the gateway refuses the machine shows its wall also where a
// firewall of the machine hides who calls. Those of the machine on the uplink stand for that range,
// since the gateway has some there too, and to those it says nothing.
func closed(policy gateway.Policy, machine []netip.Addr) (all []netip.Addr) {
	all = slices.Clone(machine)
	// What is refused of a range is its beginning, or it begins where something else ends.
	var ends []netip.Addr
	for _, one := range slices.Concat(policy.Allowed, unsent, []netip.Prefix{policy.Job, policy.Uplink}) {
		ends = append(ends, after(one))
	}
	for _, one := range slices.Concat(policy.Denied, policy.Closed) {
		first := one.Addr()
		for _, address := range append([]netip.Addr{first.Next(), first}, ends...) {
			if one.Contains(address) && !policy.Allows(address) && !policy.Uplink.Contains(address) && !staysIn(policy.Job, address) {
				all = append(all, address)
				break
			}
		}
	}
	slices.SortFunc(all, netip.Addr.Compare)
	return slices.Compact(all)
}

// staysIn reports whether the kernel of a job may send nothing for an address to its gateway: it is
// its own, a neighbour's or nobody's.
func staysIn(job netip.Prefix, address netip.Addr) bool {
	return job.Contains(address) || slices.ContainsFunc(unsent, func(one netip.Prefix) bool { return one.Contains(address) })
}

// after is the address that follows a range of IPv4. After the last one there is none.
func after(one netip.Prefix) netip.Addr {
	last := one.Addr().As4()
	for bit := one.Bits(); bit < 32; bit++ {
		last[bit/8] |= 1 << (7 - bit%8)
	}
	return netip.AddrFrom4(last).Next()
}

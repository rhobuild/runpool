// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"net/netip"

	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/egress"
)

// networks holds each allowance against what egress lets one be, and against what is
// denied to every job, which wins. A range stands once: whoever takes it out of one
// place would believe that it is closed, or open, while another place still has it.
func (j judge) networks() {
	denials, atAll := j.taken["network.denyCIDRs"], j.taken["everyProfile.allowPrivateCIDRs"]
	j.repeated(denials, nil)
	denied := map[netip.Prefix]document.Value{}
	for i, one := range j.Network.DenyCIDRs {
		denied[one] = denials[i]
	}
	every := j.repeated(atAll, nil)
	j.allowances(j.EveryProfile.AllowPrivateCIDRs, atAll, denied)
	for i, p := range j.Profiles {
		own := j.taken[item("profiles", i)+".allowPrivateCIDRs"]
		j.repeated(own, every)
		j.allowances(p.AllowPrivateCIDRs, own, denied)
	}
}

// allowances looks for a denied range that holds the whole of each, from the widest on:
// there are 32 at most that may, however many are denied.
func (j judge) allowances(allowed []netip.Prefix, at []document.Value, denied map[netip.Prefix]document.Value) {
	for i, one := range allowed {
		if err := egress.CheckAllowance(one, nil); err != nil {
			j.wrong(at[i], "%v", err)
			continue
		}
		for bits := 1; bits <= one.Bits(); bits++ {
			wider := netip.PrefixFrom(one.Addr(), bits).Masked()
			if by, is := denied[wider]; is {
				j.wrong(at[i], "%v (line %d)", egress.CheckAllowance(one, []netip.Prefix{wider}), by.Place.Line)
				break
			}
		}
	}
}

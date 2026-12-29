// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package v1

import (
	"cmp"
	"net/netip"
	"slices"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/config/scalar"
	"github.com/rhobuild/runpool/v2/internal/egress"
)

// network opens and closes what 1.x did. There an allowance won over a denial, and in version 2 the
// denial wins, so what was open leaves the ranges that are closed.
func (t *translation) network(f *config.File) {
	const unsafe = "unsafe-open-egress"
	if t.word("network.profile", "public-internet-only", unsafe) == unsafe {
		at, gateway := t.given["network.profile"], capsule.Gateway()
		f.Network.UnsafePrivateNetworks = true
		t.tell(at, "a job reached all that this machine reaches. unsafePrivateNetworks opens the private networks and those of this machine. "+
			"This machine itself, its containers, what a cloud serves to its machines and the ranges kept for a purpose, such as 100.64.0.0/10, stay closed until allowPrivateCIDRs names them. "+
			"What denyCIDRs has is closed to every job all the same")
		t.tell(at, "a job had no gateway, and it has one now that takes %v of its cpu, %v of its memory and %d of its pids. Each profile has that much more than its tier had: "+
			"write less when this machine has no room for it", scalar.Processors(gateway.Processors), scalar.Size(gateway.Memory), gateway.Processes)
	} else {
		t.tell(cmp.Or(t.given["network.profile"], t.given["network"], t.given[""]), "a job had HTTP and HTTPS alone, by a proxy, and it reaches the internet by any port now")
	}
	var allowed, denied []netip.Prefix
	for _, field := range t.items("network.allowPrivateCIDRs") {
		allowed = with(allowed, says(t.old, field, netip.Prefix{}, addresses))
	}
	if slices.ContainsFunc(allowed, func(one netip.Prefix) bool { return !one.IsSingleIP() }) {
		t.tell(t.given["network.allowPrivateCIDRs"], "no range opens this machine itself now, nor the networks of its Docker, nor what a cloud serves to it, also when it has them: "+
			"each needs an entry of its own. Add the address of each service of this machine that a job needs")
	}
	for _, field := range t.items("network.denyCIDRs") {
		one := says(t.old, field, netip.Prefix{}, addresses)
		if slices.ContainsFunc(allowed, one.Overlaps) {
			t.tell(t.given[field], "allowPrivateCIDRs has some of it too, and a denial wins now: only the rest of it is written")
		}
		parts := []netip.Prefix{one}
		if one.IsValid() && one.Bits() == 0 { // Version 2 takes no range of every address.
			parts = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/1"), netip.MustParsePrefix("128.0.0.0/1")}
		}
		for _, part := range parts {
			denied = with(denied, egress.Without(part, allowed)...)
		}
	}
	f.EveryProfile.AllowPrivateCIDRs, f.Network.DenyCIDRs = allowed, denied
}

// with adds to a list what it does not have.
func with[T comparable](list []T, others ...T) []T {
	for _, one := range others {
		if !slices.Contains(list, one) {
			list = append(list, one)
		}
	}
	return list
}

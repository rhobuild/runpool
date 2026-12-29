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
func (t *translator) network(f *config.File) {
	const openEgress = "unsafe-open-egress"
	if t.enumValue("network.profile", "public-internet-only", openEgress) == openEgress {
		at, gateway := t.values["network.profile"], capsule.Gateway()
		f.Network.UnsafePrivateNetworks = true
		t.addNotice(at, "a job reached all that this machine reaches. unsafePrivateNetworks opens the private networks and those of this machine. "+
			"This machine itself, its containers, what a cloud serves to its machines and the ranges kept for a purpose, such as 100.64.0.0/10, stay closed until allowPrivateCIDRs names them. "+
			"What denyCIDRs has is closed to every job all the same")
		t.addNotice(at, "a job had no gateway, and it has one now that takes %v of its cpu, %v of its memory and %d of its pids. Each profile has that much more than its tier had: "+
			"write less when this machine has no room for it", scalar.Processors(gateway.Processors), scalar.Size(gateway.Memory), gateway.Processes)
	} else {
		t.addNotice(cmp.Or(t.values["network.profile"], t.values["network"], t.values[""]), "a job had HTTP and HTTPS alone, by a proxy, and it reaches the internet by any port now")
	}
	var allowed, denied []netip.Prefix
	for _, field := range t.itemPaths("network.allowPrivateCIDRs") {
		allowed = appendNew(allowed, valueOr(t.source, field, netip.Prefix{}, parseIPv4Range))
	}
	if slices.ContainsFunc(allowed, func(prefix netip.Prefix) bool { return !prefix.IsSingleIP() }) {
		t.addNotice(t.values["network.allowPrivateCIDRs"], "no range opens this machine itself now, nor the networks of its Docker, nor what a cloud serves to it, also when it has them: "+
			"each needs an entry of its own. Add the address of each service of this machine that a job needs")
	}
	for _, field := range t.itemPaths("network.denyCIDRs") {
		prefix := valueOr(t.source, field, netip.Prefix{}, parseIPv4Range)
		if slices.ContainsFunc(allowed, prefix.Overlaps) {
			t.addNotice(t.values[field], "allowPrivateCIDRs has some of it too, and a denial wins now: only the rest of it is written")
		}
		parts := []netip.Prefix{prefix}
		if prefix.IsValid() && prefix.Bits() == 0 { // Version 2 takes no range of every address.
			parts = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/1"), netip.MustParsePrefix("128.0.0.0/1")}
		}
		for _, part := range parts {
			denied = appendNew(denied, egress.Without(part, allowed)...)
		}
	}
	f.EveryProfile.AllowPrivateCIDRs, f.Network.DenyCIDRs = allowed, denied
}

// appendNew adds to a list what it does not have.
func appendNew[T comparable](list []T, others ...T) []T {
	for _, other := range others {
		if !slices.Contains(list, other) {
			list = append(list, other)
		}
	}
	return list
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package egress

import (
	"net/netip"
	"slices"
)

// private are the ranges with which anybody numbers networks of his own.
var private = ranges("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")

// special are the others that IANA keeps for a purpose and that are not reached over the
// internet, and those of multicast.
var special = ranges(
	"0.0.0.0/8",
	"100.64.0.0/10", // of carriers, and clouds serve their machines from it
	"127.0.0.0/8",
	"169.254.0.0/16",
	"192.0.0.0/24",
	"192.0.2.0/24",
	"192.88.99.0/24",
	"198.18.0.0/15",
	"198.51.100.0/24",
	"203.0.113.0/24",
	"224.0.0.0/4",
	"240.0.0.0/4",
)

// clouds are the addresses by which a cloud serves each of its machines, and no other, and
// that lie where an allowance may be meant for something else. Those of other clouds are
// link-local, where an allowance opens one address at a time.
var clouds = ranges(
	"100.80.80.80/32",    // UCloud
	"100.96.0.96/32",     // Volcengine and BytePlus
	"100.100.100.200/32", // Alibaba
	"168.63.129.16/32",   // Azure
	"192.0.0.192/32",     // Oracle, in its old form
)

// always are the ranges that are closed on every machine whose operator opens none.
var always = tidy(slices.Concat(private, special, clouds))

// nowhere are those of which no address is the other end of a connection.
var nowhere = ranges("0.0.0.0/32", "127.0.0.0/8", "224.0.0.0/4", "255.255.255.255/32")

// linkLocal is where the machines of a cloud ask for what is theirs alone.
var linkLocal = netip.MustParsePrefix("169.254.0.0/16")

func ranges(texts ...string) (all []netip.Prefix) {
	for _, text := range texts {
		all = append(all, netip.MustParsePrefix(text))
	}
	return all
}

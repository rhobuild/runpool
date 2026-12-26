// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package egress

import "net/netip"

// always are the ranges that are closed on every machine: those that IANA keeps for a
// purpose and that are not reached over the internet, those of multicast, and the address
// of a cloud that looks like one of the internet.
var always = ranges(
	"0.0.0.0/8",
	"10.0.0.0/8",
	"100.64.0.0/10",
	"127.0.0.0/8",
	"168.63.129.16/32", // by which Azure serves each of its machines, and no other
	"169.254.0.0/16",
	"172.16.0.0/12",
	"192.0.0.0/24",
	"192.0.2.0/24",
	"192.88.99.0/24",
	"192.168.0.0/16",
	"198.18.0.0/15",
	"198.51.100.0/24",
	"203.0.113.0/24",
	"224.0.0.0/4",
	"240.0.0.0/4",
)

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

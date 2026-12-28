// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"context"
	"fmt"
	"net/netip"
)

// Addresses gives every address of the interfaces of the machine, or of the container that asks, of
// both families, loopback too. One of IPv6 that holds on its link alone names its interface, since
// without it nobody can call it from here. The answer is whole or it is an error, which the one of the
// standard library is not: it passes over the word of the kernel that the list changed meanwhile. As
// Read, it is of Linux alone.
func Addresses(ctx context.Context) ([]netip.Addr, error) { return addresses(ctx, open) }

const familyIPv6 = 10

// owned is an address, and the number of its interface.
type owned struct {
	address netip.Addr
	link    int
}

// ownedLists are one for each family. Asked for both at once, a kernel gives two lists as one.
var ownedLists = []list[owned]{
	{name: "addresses", question: askAddresses, entry: anAddress, family: familyIPv4, fixed: sizeOfAddress, read: ofOwned},
	{name: "addresses of IPv6", optional: true, question: askAddresses, entry: anAddress, family: familyIPv6, fixed: sizeOfAddress, read: ofOwned},
}

func addresses(ctx context.Context, open opener) ([]netip.Addr, error) {
	return patiently(ctx, open, "the addresses of the machine", withTheirLinks)
}

// withTheirLinks reads the interfaces after the addresses, so one that is not there any more took its
// addresses along.
func withTheirLinks(s socket) (all []netip.Addr, err error) {
	var asked uint32
	var found []owned
	for _, l := range ownedLists {
		some, err := unchanged(s, l, &asked)
		if err != nil {
			return nil, err
		}
		found = append(found, some...)
	}
	links, err := byNumber(s, &asked)
	if err != nil {
		return nil, err
	}
	for _, one := range found {
		link, there := links[one.link]
		if !there {
			continue
		}
		if one.address.Is6() && one.address.IsLinkLocalUnicast() {
			one.address = one.address.WithZone(link.Name)
		}
		all = append(all, one.address)
	}
	return all, nil
}

func ofOwned(fixed []byte, values map[uint16][]byte) ([]owned, error) {
	own := values[addressOwn]
	if own == nil {
		own = values[addressFar]
	}
	address, ok := netip.AddrFromSlice(own)
	if !ok || address.Is4() != (fixed[0] == familyIPv4) {
		return nil, fmt.Errorf("an address has %d bytes", len(own))
	}
	return []owned{{address, int(int32(order.Uint32(fixed[4:])))}}, nil
}

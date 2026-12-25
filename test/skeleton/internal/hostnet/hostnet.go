// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package hostnet reads the networks of the machine that the program runs
// on, and hears from the kernel when they change.
package hostnet

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
)

// Link is one interface with all its addresses.
type Link struct {
	Name      string         `json:"name"`
	Addresses []netip.Prefix `json:"addresses"`
}

// Links reads every interface, in the order of their names.
func Links() ([]Link, error) {
	found, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	links := make([]Link, 0, len(found))
	for _, one := range found {
		held, err := one.Addrs()
		if err != nil {
			return nil, fmt.Errorf("the addresses of %s: %w", one.Name, err)
		}
		link := Link{Name: one.Name}
		for _, address := range held {
			prefix, err := netip.ParsePrefix(address.String())
			if err != nil {
				return nil, fmt.Errorf("an address of %s: %w", one.Name, err)
			}
			link.Addresses = append(link.Addresses, prefix)
		}
		links = append(links, link)
	}
	Sort(links)
	return links, nil
}

// Sort puts the links and the addresses of each in one order, so that two
// readings can be compared.
func Sort(links []Link) {
	for _, link := range links {
		slices.SortFunc(link.Addresses, netip.Prefix.Compare)
	}
	slices.SortFunc(links, func(a, b Link) int { return strings.Compare(a.Name, b.Name) })
}

// Reachable are the IPv4 addresses that a neighbour could speak to: all but
// those of the loopback.
func Reachable(links []Link) []netip.Addr {
	var all []netip.Addr
	for _, link := range links {
		for _, prefix := range link.Addresses {
			if address := prefix.Addr(); address.Is4() && !address.IsLoopback() {
				all = append(all, address)
			}
		}
	}
	return all
}

// Equal says whether two readings are the same.
func Equal(a, b []Link) bool {
	return slices.EqualFunc(a, b, func(a, b Link) bool {
		return a.Name == b.Name && slices.Equal(a.Addresses, b.Addresses)
	})
}

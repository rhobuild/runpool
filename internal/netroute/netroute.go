// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package netroute says by which way the packets of the container that it runs in go, and whom
// that one asks for names. The kernel takes a way only from who has the right to it, and only on
// Linux, where every container is.
package netroute

import (
	"fmt"
	"net"
	"net/netip"
)

// Default makes a gateway of IPv4 the default route. That there is one already is an error.
func Default(gateway netip.Addr) error {
	if err := byDefault(gateway); err != nil {
		return fmt.Errorf("the default route by %s: %w", gateway, err)
	}
	return nil
}

// Neighbour has the kernel send what is for an address out by a link, to a hardware address that
// is given. So it asks nobody who has the address, and drops nothing because nobody answers. It
// takes the place of what the kernel knew of that address.
func Neighbour(address netip.Addr, link string, hardware net.HardwareAddr) error {
	if err := neighbour(address, link, hardware); err != nil {
		return fmt.Errorf("the way to %s by %s of %s: %w", address, hardware, link, err)
	}
	return nil
}

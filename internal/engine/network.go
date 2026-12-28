// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import "net/netip"

// Network is a network that Runpool made, with its one IPv4 range.
type Network struct {
	ID    string
	Range netip.Prefix
}

// JobNetwork is the closed network of a job and the one way out of it.
type JobNetwork struct {
	Network
	Gateway string     // the container, which runs and has no policy yet
	Address netip.Addr // of the gateway on this network
}

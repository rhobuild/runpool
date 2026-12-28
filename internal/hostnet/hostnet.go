// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package hostnet reads which networks the machine is on, and hears when they change. What
// it names is closed to jobs, so an answer is whole or it is an error. It also gives the addresses
// of the machine and of what kind each of its interfaces is, with which it is tried whether a job
// reaches them.
//
// Of the networks it reads those of IPv4 alone: the one of a job has no IPv6, and its gateway
// lets none pass. A network that no address, route, rule or next hop of the machine names is
// not known here, such as one that only its router knows, one behind a VPN that takes all the
// traffic and gives it no route of its own, or one behind IPsec that has policies and no route:
// the kernel tells its policies to CAP_NET_ADMIN alone. The operator denies those himself.
// Where a tunnel sends its packets is not read either: the machine gets there by its routes, as
// to any other address.
package hostnet

import (
	"context"
	"net/netip"
	"slices"
)

// Networks are the ranges that the kernel of the machine names: in the addresses of its
// interfaces, up or down, in the routes and the rules of all its tables, and in the next hops
// that routes share. Whatever it does with a range, to name it sets it apart from the
// internet. A default route sets nothing apart, nor does one that is written in pieces.
//
// Each list is in the order of its addresses and has nothing twice, so the same networks
// always read the same.
type Networks struct {
	// Own is what the machine takes for itself: its addresses, such as 10.0.0.7/32, the
	// broadcast ones of its networks, which it hears and does not answer, and each range that
	// a local route gives it, such as 127.0.0.0/8.
	Own []netip.Prefix
	// Others is every other range that is named, such as 10.0.0.0/24: the networks of its
	// interfaces, the other end of a link, its routers, what is behind them or a VPN, and what
	// it is told to refuse. A range may be in both lists, as an own address is that has no
	// network around it.
	Others []netip.Prefix
}

// Read gives the networks as they are now. It is of Linux alone: elsewhere it is an error,
// since what another system tells without its routes is half an answer.
func Read(ctx context.Context) (Networks, error) { return read(ctx, open) }

// Hear calls changed once as soon as it listens, since what changed before made no news, and
// again after a link, an address, a route, a rule or a next hop changes. From the end of a call
// to the next one passes a second or more, and that one stands for all that came meanwhile. A
// call says no more than that it is time to read again.
//
// It ends with no error when the context does, after which it calls nobody, and with one when
// nothing more is heard.
func Hear(ctx context.Context, changed func()) error { return hear(ctx, open, changed) }

func (n Networks) equal(other Networks) bool {
	return slices.Equal(n.Own, other.Own) && slices.Equal(n.Others, other.Others)
}

// gather makes the answer out of what the lists name.
func gather(all []named) (n Networks) {
	ways := map[string][]netip.Prefix{}
	for _, one := range all {
		switch {
		case one.network.Bits() == 0: // Every address sets none apart.
		case one.own:
			n.Own = append(n.Own, one.network)
		case one.way != "":
			ways[one.way] = append(ways[one.way], one.network)
		default:
			n.Others = append(n.Others, one.network)
		}
	}
	for _, ranges := range ways {
		n.Others = append(n.Others, apart(once(ranges))...)
	}
	n.Own, n.Others = once(n.Own), once(n.Others)
	return n
}

// almostAll is three quarters of all addresses. A default route in pieces has more: what it
// leaves out is little beside the eighth that is multicast and reserved.
const almostAll = 3 << 30

// apart gives which ranges of one way are set apart. The widest are not when they make almost
// every address, since they are a default route in pieces: a VPN writes two halves to go
// before the one that is there, or all but the private ranges. What lies inside a piece was
// written for its own sake.
func apart(ranges []netip.Prefix) []netip.Prefix {
	for {
		var widest netip.Prefix
		var inside []netip.Prefix
		addresses := uint64(0)
		for _, one := range ranges { // A range comes before those that lie in it.
			if widest.Overlaps(one) {
				inside = append(inside, one)
				continue
			}
			widest = one
			addresses += 1 << (32 - one.Bits())
		}
		if addresses <= almostAll {
			return ranges
		}
		ranges = inside
	}
}

func once(ranges []netip.Prefix) []netip.Prefix {
	slices.SortFunc(ranges, netip.Prefix.Compare)
	return slices.Compact(ranges)
}

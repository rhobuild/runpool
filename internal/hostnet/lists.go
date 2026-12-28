// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"
)

// list is one of the lists of the kernel, and T is what is read of its entries.
type list[T any] struct {
	name     string
	optional bool   // a kernel may be built without it
	question uint16 // the kind of the message that asks for it
	entry    uint16 // the kind of those that answer
	family   byte   // the one that is asked for. An entry of another is passed over
	fixed    int    // the bytes of an entry before its attributes
	read     func(fixed []byte, values map[uint16][]byte) ([]T, error)
}

// lists are those that name ranges.
var lists = []list[named]{
	{name: "addresses", question: askAddresses, entry: anAddress, family: familyIPv4, fixed: sizeOfAddress, read: ofAddress},
	{name: "routes", question: askRoutes, entry: aRoute, family: familyIPv4, fixed: sizeOfWay, read: ofRoute},
	{name: "rules", optional: true, question: askRules, entry: aRule, family: familyIPv4, fixed: sizeOfWay, read: ofRule},
	{name: "next hops", optional: true, question: askNextHops, entry: aNextHop, family: familyIPv4, fixed: sizeOfNextHop, read: ofNextHop},
}

const (
	anAddress    = 20
	askAddresses = 22
	aRoute       = 24
	askRoutes    = 26
	aRule        = 32
	askRules     = 34
	aNextHop     = 104
	askNextHops  = 106

	sizeOfAddress = 8
	sizeOfWay     = 12 // of a route and of a rule
	sizeOfNextHop = 8

	familyIPv4 = 2
)

// The attributes that are read. A route and a rule have the same number for the same thing.
const (
	addressFar = 1 // the other end of the link, or the address itself where it has none
	addressOwn = 2

	wayTo      = 1
	wayFrom    = 2 // of a rule. A route of IPv4 has none
	wayRouter  = 5
	waySeveral = 9 // the routers of a route that has more than one

	sizeOfRouter = 8 // what stands before the attributes of each of several routers

	nextHopRouter = 6
)

// What a route says of itself.
const (
	routeOn        = 1     // it leads on, and refuses nothing
	routeLocal     = 2     // the machine answers it
	routeBroadcast = 3     // the machine hears it, with its neighbours
	routeLearned   = 0x200 // what the kernel remembers of one address, and no route
)

// named is a range that a list names.
type named struct {
	network netip.Prefix
	own     bool
	way     string // the way of a route that leads on. Nothing else has one
}

// ofAddress reads an address of an interface. The range around it is that of the other end
// of the link, which has nothing to do with the machine's own address.
func ofAddress(fixed []byte, values map[uint16][]byte) ([]named, error) {
	own, far := values[addressOwn], values[addressFar]
	if own == nil {
		own = far
	}
	if far == nil {
		far = own
	}
	itself, err := ipv4(own, 32)
	if err != nil {
		return nil, err
	}
	around, err := ipv4(far, fixed[1])
	if err != nil {
		return nil, err
	}
	return []named{{network: itself, own: true}, {network: around}}, nil
}

// ofRoute reads a route, whatever becomes of what goes by it. A router is named too: it is a
// neighbour, and need not be in a network of the machine.
func ofRoute(fixed []byte, values map[uint16][]byte) ([]named, error) {
	if order.Uint32(fixed[8:])&routeLearned != 0 {
		return nil, nil
	}
	network, err := within(values[wayTo], fixed[1])
	if err != nil {
		return nil, err
	}
	to := named{network: network, own: fixed[7] == routeLocal || fixed[7] == routeBroadcast}
	if fixed[7] == routeOn {
		to.way = wayOf(fixed, values)
	}
	by, err := routers(values)
	return append(by, to), err
}

// wayOf gives all that a route says but where it leads: its table, its router, its interface
// and whatever else. So two routes that differ in anything go two ways, known here or not.
func wayOf(fixed []byte, values map[uint16][]byte) string {
	way := slices.Clone(fixed[2:])
	for _, kind := range slices.Sorted(maps.Keys(values)) {
		if kind != wayTo {
			way = order.AppendUint16(order.AppendUint16(way, kind), uint16(len(values[kind])))
			way = append(way, values[kind]...)
		}
	}
	return string(way)
}

// routers gives those that a route goes by: one, or several with a piece of the message each.
func routers(values map[uint16][]byte) (all []named, err error) {
	each := []map[uint16][]byte{values}
	for several := values[waySeveral]; len(several) > 0; {
		if len(several) < sizeOfRouter {
			return nil, fmt.Errorf("%d bytes are left, which hold no router", len(several))
		}
		size := int(order.Uint16(several))
		if size < sizeOfRouter || size > len(several) {
			return nil, fmt.Errorf("a router says that it has %d bytes, where %d are left", size, len(several))
		}
		one, err := attributes(several[sizeOfRouter:size])
		if err != nil {
			return nil, err
		}
		each, several = append(each, one), after(several, size)
	}
	for _, one := range each {
		if address, ok := one[wayRouter]; ok {
			router, err := ipv4(address, 32)
			if err != nil {
				return nil, err
			}
			all = append(all, named{network: router})
		}
	}
	return all, nil
}

// ofRule reads both ranges of a rule: where a packet goes, and whence it comes. The table to
// which it sends them may have a default route and nothing else, so that no route names either.
func ofRule(fixed []byte, values map[uint16][]byte) ([]named, error) {
	to, err := within(values[wayTo], fixed[1])
	if err != nil {
		return nil, err
	}
	from, err := within(values[wayFrom], fixed[2])
	return []named{{network: to}, {network: from}}, err
}

// ofNextHop reads a next hop that routes share. With net.ipv4.nexthop_compat_mode at 0, a route
// that goes by one gives its number alone, and not its router.
func ofNextHop(_ []byte, values map[uint16][]byte) ([]named, error) {
	address, ok := values[nextHopRouter]
	if !ok {
		return nil, nil
	}
	router, err := ipv4(address, 32)
	return []named{{network: router}}, err
}

// within reads a range of a route or a rule, which says no address when it is every one.
func within(address []byte, bits byte) (netip.Prefix, error) {
	if address == nil && bits == 0 {
		address = make([]byte, 4)
	}
	return ipv4(address, bits)
}

func ipv4(address []byte, bits byte) (netip.Prefix, error) {
	if len(address) != 4 {
		return netip.Prefix{}, fmt.Errorf("an address has %d bytes", len(address))
	}
	if bits > 32 {
		return netip.Prefix{}, fmt.Errorf("a range has %d bits", bits)
	}
	return netip.PrefixFrom(netip.AddrFrom4([4]byte(address)), int(bits)).Masked(), nil
}

// ask is the message that asks for the whole of a list. Its body is an entry that says its
// family and nothing more.
func (l list[T]) ask(sequence uint32) []byte {
	size := sizeOfHeader + l.fixed
	out := order.AppendUint32(make([]byte, 0, size), uint32(size))
	out = order.AppendUint16(out, l.question)
	out = order.AppendUint16(out, flagRequest|flagWhole)
	out = order.AppendUint32(out, sequence)
	out = order.AppendUint32(out, 0) // The kernel fills in who asks.
	out = append(out, l.family)
	return out[:size]
}

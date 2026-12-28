// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"context"
	"net/netip"
	"os"
	"slices"
)

// kernel stands for that of Linux: it answers each question for a list with the entries that
// it has at that moment, and tells its news to whoever asked for their group.
type kernel struct {
	addresses, routes, rules, nextHops, links, addresses6 [][]byte
	// asked is called before each answer, with the number of the question, from 1.
	asked func(question int)
	// say changes what is said for a list, 0 for the addresses, 1 for the routes, 2 for the rules,
	// 3 for the next hops, 4 for the links and 5 for the addresses of IPv6. Nil says the list and
	// that it has ended.
	say func(list int, sequence uint32, whole []part) []part
	// refuses is why it takes no question.
	refuses error

	questions int
	opened    []*conversation
}

// conversation is one socket to that kernel.
type conversation struct {
	kernel *kernel
	ctx    context.Context
	groups uint32
	parts  chan heard
	given  []byte // the text of the last part, which the next one takes the place of
	closed bool
}

type heard struct {
	part
	err error
}

func (k *kernel) open(ctx context.Context, groups uint32) (socket, error) {
	c := &conversation{kernel: k, ctx: ctx, groups: groups, parts: make(chan heard, 2000)}
	k.opened = append(k.opened, c)
	return c, nil
}

func (c *conversation) send(text []byte) error {
	k := c.kernel
	if k.refuses != nil {
		return k.refuses
	}
	k.questions++
	if k.asked != nil {
		k.asked(k.questions)
	}
	// What Linux reads of a question: its header, and the family that follows.
	asked, sequence := order.Uint16(text[4:]), order.Uint32(text[8:])
	list := slices.Index([][2]uint16{{22, 2}, {26, 2}, {34, 2}, {106, 2}, {18, 0}, {22, 10}}, [2]uint16{asked, uint16(text[16])})
	if list < 0 || int(order.Uint32(text)) != len(text) || order.Uint16(text[6:]) != 0x301 {
		c.parts <- heard{part: part{text: said(2, 0, sequence, number(-22))}}
		return nil
	}
	var whole []part
	for _, entry := range [][][]byte{k.addresses, k.routes, k.rules, k.nextHops, k.links, k.addresses6}[list] {
		whole = append(whole, part{text: said([]uint16{20, 24, 32, 104, 16, 20}[list], 2, sequence, entry)})
	}
	whole = append(whole, part{text: said(3, 2, sequence, number(0))})
	if k.say != nil {
		whole = k.say(list, sequence, whole)
	}
	for _, one := range whole {
		c.parts <- heard{part: one}
	}
	return nil
}

func (c *conversation) receive() (part, error) {
	select {
	case one := <-c.parts:
		clear(c.given)
		c.given = slices.Clone(one.text)
		one.text = c.given
		return one.part, one.err
	case <-c.ctx.Done():
		return part{}, os.ErrClosed
	}
}

func (c *conversation) close() { c.closed = true }

// tell says a piece of news to whoever hears its group.
func (k *kernel) tell(group int, news heard) {
	for _, c := range k.opened {
		if c.groups&(1<<(group-1)) != 0 {
			c.parts <- news
		}
	}
}

// said is one message as the kernel writes it.
func said(kind, flags uint16, sequence uint32, body []byte) []byte {
	out := order.AppendUint32(nil, uint32(16+len(body)))
	out = order.AppendUint16(out, kind)
	out = order.AppendUint16(out, flags)
	out = order.AppendUint32(out, sequence)
	out = order.AppendUint32(out, 4321) // the port of who asked
	return padded(append(out, body...))
}

func number(one int32) []byte { return order.AppendUint32(nil, uint32(one)) }

func padded(text []byte) []byte { return append(text, make([]byte, -len(text)&3)...) }

func value(kind uint16, text []byte) []byte {
	out := order.AppendUint16(nil, uint16(4+len(text)))
	return padded(append(order.AppendUint16(out, kind), text...))
}

func with(fixed []byte, values ...[]byte) []byte {
	return slices.Concat(append([][]byte{fixed}, values...)...)
}

func ip(text string) []byte { return netip.MustParseAddr(text).AsSlice() }

// held is an address of an interface, with the range around it. In Linux the one of the
// other end is the same where the link has none.
func held(own, far string) []byte {
	around := netip.MustParsePrefix(far)
	return with([]byte{2, byte(around.Bits()), 0, 0, 7, 0, 0, 0}, value(1, around.Addr().AsSlice()), value(2, ip(own)), value(3, []byte("eth0\x00")))
}

// kinds of route
const (
	unicast     = 1
	local       = 2
	broadcast   = 3
	blackhole   = 6
	unreachable = 7
	prohibit    = 8
	throw       = 9
)

// route is one to a range, in a table, by what the values say.
func route(kind byte, table uint32, to string, values ...[]byte) []byte {
	return way(kind, table, 0, to, values...)
}

// rule sends what goes to a range to a table.
func rule(table uint32, flags uint32, to string) []byte {
	return way(1, table, flags, to, value(6, number(100)))
}

// ruleFrom sends what comes from a range to a table.
func ruleFrom(from string, table byte) []byte {
	network := netip.MustParsePrefix(from)
	fixed := []byte{2, 0, byte(network.Bits()), 0, table, 0, 0, 1, 0, 0, 0, 0}
	return with(fixed, value(15, order.AppendUint32(nil, uint32(table))), value(2, network.Addr().AsSlice()))
}

// nextHop is one of IPv4 that routes may share, by its number.
func nextHop(id uint32, values ...[]byte) []byte {
	return with([]byte{2, 0, 0, 0, 0, 0, 0, 0}, append([][]byte{value(1, order.AppendUint32(nil, id))}, values...)...)
}

// link is an interface, by its number and its name.
func link(index int32, name string, values ...[]byte) []byte {
	fixed := slices.Concat(make([]byte, 4), number(index), make([]byte, 8))
	return with(fixed, append([][]byte{value(3, append([]byte(name), 0))}, values...)...)
}

func way(kind byte, table, flags uint32, to string, values ...[]byte) []byte {
	network := netip.MustParsePrefix(to)
	short := byte(252) // for a number that has no room there
	if table < 256 {
		short = byte(table)
	}
	fixed := append([]byte{2, byte(network.Bits()), 0, 0, short, 3, 0, kind}, order.AppendUint32(nil, flags)...)
	values = append([][]byte{value(15, order.AppendUint32(nil, table))}, values...)
	if network.Bits() > 0 {
		values = append(values, value(1, network.Addr().AsSlice()))
	}
	return with(fixed, values...)
}

// leads are routes of the main table that go on by one router.
func leads(router string, to ...string) (all [][]byte) {
	for _, one := range to {
		all = append(all, route(unicast, 254, one, by(router)))
	}
	return all
}

func by(router string) []byte { return value(5, ip(router)) }

// among are several routers of one route.
func among(routers ...string) []byte { return value(9, eachOf(routers)) }

func eachOf(routers []string) []byte {
	var each []byte
	for _, one := range routers {
		inner := by(one)
		each = append(order.AppendUint16(each, uint16(8+len(inner))), 0, 0, 7, 0, 0, 0)
		each = append(each, inner...)
	}
	return each
}

func ranges(texts ...string) (all []netip.Prefix) {
	for _, text := range texts {
		all = append(all, netip.MustParsePrefix(text))
	}
	return all
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"net/netip"
	"slices"
	"testing"
)

// allBut gives the widest ranges that make every address but those of some.
func allBut(some ...string) []string {
	var split func(one netip.Prefix, out []netip.Prefix) []string
	split = func(one netip.Prefix, out []netip.Prefix) []string {
		switch {
		case slices.Contains(out, one):
			return nil
		case !slices.ContainsFunc(out, one.Overlaps):
			return []string{one.String()}
		}
		low, bits := one.Addr().As4(), one.Bits()
		high := low
		high[bits/8] |= 0x80 >> (bits % 8)
		return append(split(netip.PrefixFrom(netip.AddrFrom4(low), bits+1), out), split(netip.PrefixFrom(netip.AddrFrom4(high), bits+1), out)...)
	}
	return split(netip.MustParsePrefix("0.0.0.0/0"), ranges(some...))
}

// TestADefaultRouteInPiecesSetsNothingApart, and what stands beside it does. With its pieces
// closed no job would reach the internet.
func TestADefaultRouteInPiecesSetsNothingApart(t *testing.T) {
	const vpn = "10.8.0.1"
	halves, quarters := []string{"0.0.0.0/1", "128.0.0.0/1"}, []string{"0.0.0.0/2", "64.0.0.0/2", "128.0.0.0/2", "192.0.0.0/2"}
	public := allBut("0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.168.0.0/16", "224.0.0.0/3", "51.15.7.9/32")
	for name, test := range map[string]struct {
		routes [][]byte
		others []string
	}{
		"two halves":                      {leads(vpn, halves...), nil},
		"four quarters":                   {leads(vpn, quarters...), nil},
		"a half and two quarters":         {leads(vpn, "0.0.0.0/1", "128.0.0.0/2", "192.0.0.0/2"), nil},
		"all but the private ranges":      {leads(vpn, allBut("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")...), nil},
		"all that is public, but its end": {leads(vpn, public...), nil},
		"three forms of it at once":       {leads(vpn, slices.Concat([]string{"0.0.0.0/0"}, halves, quarters)...), nil},
		"the same one twice":              {leads(vpn, append(halves, halves...)...), nil},
		"a network inside a piece":        {leads(vpn, append(public, "25.0.0.0/8")...), []string{"25.0.0.0/8"}},
		"a quarter inside a half":         {leads(vpn, append(halves, "64.0.0.0/2")...), []string{"64.0.0.0/2"}},
		"a network by another router":     {append(leads(vpn, allBut("25.0.0.0/8")...), leads("51.15.7.1", "25.0.0.0/8")...), []string{"25.0.0.0/8", "51.15.7.1/32"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := read(t.Context(), (&kernel{routes: test.routes}).open)
			want := Networks{Others: once(append(ranges(test.others...), ranges(vpn+"/32")...))}
			if err != nil || !got.equal(want) {
				t.Errorf("it reads %v, %v, and not %v", got, err, want)
			}
		})
	}
}

// TestPiecesOfNoDefaultRouteAreSetApart: they leave out too much, or no one way has them all.
func TestPiecesOfNoDefaultRouteAreSetApart(t *testing.T) {
	const low, high = "0.0.0.0/1", "128.0.0.0/1"
	link := func(number byte) []byte { return value(4, []byte{number, 0, 0, 0}) }
	for name, test := range map[string]struct {
		kernel kernel
		others []string
	}{
		"one half":               {kernel{routes: [][]byte{route(unicast, 254, high)}}, []string{high}},
		"one half, twice over":   {kernel{routes: leads("51.15.7.1", high, "128.0.0.0/2", "192.0.0.0/2")}, []string{"51.15.7.1/32", high, "128.0.0.0/2", "192.0.0.0/2"}},
		"three quarters":         {kernel{routes: [][]byte{route(unicast, 254, low), route(unicast, 254, "128.0.0.0/2")}}, []string{low, "128.0.0.0/2"}},
		"in two tables":          {kernel{routes: [][]byte{route(unicast, 1254, low), route(unicast, 1255, high)}}, []string{low, high}},
		"by two routers":         {kernel{routes: append(leads("51.15.7.1", low), leads("51.15.7.2", high)...)}, []string{low, "51.15.7.1/32", "51.15.7.2/32", high}},
		"by two interfaces":      {kernel{routes: [][]byte{route(unicast, 254, low, link(2)), route(unicast, 254, high, link(3))}}, []string{low, high}},
		"one has no carrier":     {kernel{routes: [][]byte{way(unicast, 254, 0x10, low), way(unicast, 254, 0, high)}}, []string{low, high}},
		"by two next hops":       {kernel{routes: [][]byte{route(unicast, 254, low, value(30, number(10))), route(unicast, 254, high, value(30, number(11)))}}, []string{low, high}},
		"one of them is refused": {kernel{routes: [][]byte{route(blackhole, 254, low), route(unicast, 254, high)}}, []string{low, high}},
		"both are refused":       {kernel{routes: [][]byte{route(blackhole, 254, low), route(blackhole, 254, high)}}, []string{low, high}},
		"of a rule and a route":  {kernel{routes: [][]byte{route(unicast, 100, high)}, rules: [][]byte{rule(100, 0, low)}}, []string{low, high}},
		"of two rules":           {kernel{rules: [][]byte{rule(0, 0, low), rule(0, 0, high)}}, []string{low, high}},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := read(t.Context(), test.kernel.open); err != nil || !got.equal(Networks{Others: ranges(test.others...)}) {
				t.Errorf("it reads %v, %v", got, err)
			}
		})
	}
}

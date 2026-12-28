// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"net/netip"
	"slices"
	"syscall"
	"testing"
)

// held6 is an address of IPv6 of an interface, by its number.
func held6(link byte, own string) []byte {
	return with([]byte{10, 64, 0, 0, link, 0, 0, 0}, value(1, ip(own)))
}

func TestEachAddressIsReadWithItsInterface(t *testing.T) {
	k := &kernel{
		links:     [][]byte{link(1, "lo"), link(7, "eth0")},
		addresses: [][]byte{held("10.0.0.7", "10.0.0.0/24"), held("10.8.0.2", "10.8.0.1/32")}, // The second is of a tunnel.
		addresses6: [][]byte{held6(1, "::1"), held6(7, "fd00::7"), held6(7, "fe80::7"),
			with([]byte{10, 128, 0, 0, 7, 0, 0, 0}, value(1, ip("fd00::1")), value(2, ip("fd00::8"))), // The other end is not of the machine.
			held6(9, "fe80::9")}, // Its interface has left since.
	}
	want := []string{"10.0.0.7", "10.8.0.2", "::1", "fd00::7", "fe80::7%eth0", "fd00::8"}
	for _, has6 := range []bool{true, false} {
		if !has6 {
			want = want[:2]
			k.say = func(list int, sequence uint32, whole []part) []part {
				if list == 5 {
					return []part{{text: said(2, 0, sequence, number(-int32(syscall.EAFNOSUPPORT)))}} // This kernel has no IPv6.
				}
				return whole
			}
		}
		got, err := addresses(t.Context(), k.open)
		if err != nil || !slices.EqualFunc(got, want, func(a netip.Addr, text string) bool { return a.String() == text }) {
			t.Errorf("with IPv6 %t it reads %v, %v, and not %v", has6, got, err, want)
		}
	}
}

// TestAddressesThatChangedAreReadAgain, for as long as it is worth, whichever of the lists changed: one
// may lack an address that was there all the time, and nobody would try whether a job reaches it.
func TestAddressesThatChangedAreReadAgain(t *testing.T) {
	for _, changed := range []int{0, 4, 5} {
		for _, rests := range []bool{true, false} {
			k := &kernel{links: [][]byte{link(7, "eth0")}, addresses: [][]byte{held("10.0.0.7", "10.0.0.0/24")}, addresses6: [][]byte{held6(7, "fd00::7")}}
			changes := 0
			k.say = func(list int, _ uint32, whole []part) []part {
				if list != changed || rests && changes == 1 {
					return whole
				}
				changes++
				order.PutUint16(whole[1].text[6:], 0x12) // The end of the list has the mark.
				return whole[1:]
			}
			if got, err := addresses(t.Context(), k.open); (err == nil) != rests || rests && len(got) != 2 {
				t.Errorf("where the list %d changes, and rests %t, it reads %v, %v", changed, rests, got, err)
			}
		}
	}
}

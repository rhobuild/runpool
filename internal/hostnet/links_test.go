// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"maps"
	"slices"
	"testing"
)

func TestEachLinkIsReadWithItsKindAndItsAddress(t *testing.T) {
	// The kernel also says of a link in what it is a port, by another number than its own kind.
	inBridge := value(4, []byte("bridge\x00"))
	k := &kernel{links: [][]byte{
		link(1, "lo"),
		link(2, "dummy", value(1, []byte{2, 0x42, 0xac, 0x11, 0, 2}), value(18, inBridge)), // a card, whatever its name
		link(3, "br0", value(18, value(1, []byte("bridge\x00")))),
		link(4, "veth1", value(18, slices.Concat(value(1, []byte("veth\x00")), inBridge))),
	}}
	want := map[int]Link{
		1: {"lo", "", ""},
		2: {"dummy", "", "02:42:ac:11:00:02"},
		3: {"br0", "bridge", ""},
		4: {"veth1", "veth", ""},
	}
	if got, err := links(t.Context(), k.open); err != nil || !maps.Equal(got, want) {
		t.Errorf("it reads %v, %v, and not %v", got, err, want)
	}
}

func TestLinksThatAreNotWholeAreAnError(t *testing.T) {
	for name, said := range map[string][][]byte{
		"there is none":                nil,
		"one has no number":            {link(1, "lo"), link(0, "eth0")},
		"one has no name":              {link(1, "lo"), link(7, "")},
		"the kind of one is cut short": {link(1, "lo"), link(7, "eth0", value(18, []byte{9, 0}))},
	} {
		if got, err := links(t.Context(), (&kernel{links: said}).open); err == nil || got != nil {
			t.Errorf("where %s it reads %v, %v", name, got, err)
		}
	}
}

// TestLinksThatChangedAreReadAgain, for as long as it is worth: the list may lack one that was
// there all the time.
func TestLinksThatChangedAreReadAgain(t *testing.T) {
	k := &kernel{links: [][]byte{link(1, "lo"), link(7, "eth0")}}
	changes := 2
	k.say = func(_ int, _ uint32, whole []part) []part {
		if k.questions > changes {
			return whole
		}
		order.PutUint16(whole[2].text[6:], 0x12) // The end of the list has the mark.
		return slices.Delete(whole, 1, 2)
	}
	if got, err := links(t.Context(), k.open); err != nil || len(got) != 2 {
		t.Errorf("it reads %v, %v", got, err)
	}
	changes = 1000
	if got, err := links(t.Context(), k.open); err == nil || got != nil {
		t.Errorf("where they never rest it reads %v, %v", got, err)
	}
}

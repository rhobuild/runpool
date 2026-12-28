// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"slices"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/egress"
)

// parts are the whole answers to a question for each list, in one part each, whose number is 1.
func parts() [][]byte {
	return [][]byte{
		slices.Concat(said(20, 2, 1, held("51.15.7.9", "51.15.7.9/24")), said(20, 2, 1, held("10.9.0.1", "52.0.0.1/32")), said(3, 2, 1, number(0))),
		slices.Concat(said(24, 2, 1, route(unicast, 254, "0.0.0.0/0", among("51.15.7.1", "52.0.0.1"))), said(24, 2, 1, route(unicast, 1000, "25.0.0.0/8", by("51.15.7.1"))), said(3, 2, 1, number(0))),
		slices.Concat(said(32, 2, 1, rule(100, 0, "26.0.0.0/8")), said(32, 2, 1, ruleFrom("27.0.0.0/8", 100)), said(3, 2, 1, number(0))),
		slices.Concat(said(104, 2, 1, nextHop(10, value(6, ip("52.0.0.1")))), said(3, 2, 1, number(0))),
	}
}

// TestACutAnswerIsNeverWhole, wherever it is cut: it is an error, or there is more to come.
func TestACutAnswerIsNeverWhole(t *testing.T) {
	for i, whole := range parts() {
		for size := range whole {
			a := answer[named]{list: lists[i], sequence: 1}
			if last, err := a.take(whole[:size]); last {
				t.Errorf("the first %d bytes of the %d of the %s are taken for the whole, %v", size, len(whole), lists[i].name, err)
			}
		}
		a := answer[named]{list: lists[i], sequence: 1}
		if last, err := a.take(whole); !last || err != nil || len(a.found) == 0 {
			t.Errorf("the whole of the %s gives %v, %v, %v", lists[i].name, a.found, last, err)
		}
	}
}

// TestTheLastPieceNeedsNoFill, neither the last value of a message nor the last message.
func TestTheLastPieceNeedsNoFill(t *testing.T) {
	address := held("51.15.7.9", "51.15.7.9/24") // It ends with a name of five bytes and three of fill.
	whole := slices.Concat(said(20, 2, 1, address[:len(address)-3]), said(3, 2, 1, append(number(0), 0)))
	a := answer[named]{list: lists[0], sequence: 1}
	if last, err := a.take(whole[:len(whole)-3]); !last || err != nil || len(a.found) != 2 {
		t.Errorf("it gives %v, %v, %v", a.found, last, err)
	}
}

func TestAMessageThatIsNotTrueIsAnError(t *testing.T) {
	entry := func(list int, body []byte) (int, []byte) { return list, said(lists[list].entry, 2, 1, body) }
	longer := func(at, more int, text []byte) []byte { // as it says, and as it is not
		order.PutUint16(text[at:], order.Uint16(text[at:])+uint16(more))
		return text
	}
	fixed := []byte{2, 24, 0, 0, 7, 0, 0, 0}
	way := []byte{2, 24, 0, 0, 254, 3, 0, 1, 0, 0, 0, 0}
	for name, make := range map[string]func() (int, []byte){
		"it is longer than what came":         func() (int, []byte) { return 0, longer(0, 1, said(20, 2, 1, held("9.9.9.9", "9.9.9.9/8"))) },
		"it is shorter than its header":       func() (int, []byte) { return 0, append(number(15), make([]byte, 12)...) },
		"it has no length":                    func() (int, []byte) { return 0, make([]byte, 16) },
		"it has less than a header":           func() (int, []byte) { return 0, make([]byte, 15) },
		"it is as long as can be written":     func() (int, []byte) { return 0, append(number(-1), make([]byte, 12)...) },
		"an address with no body":             func() (int, []byte) { return entry(0, []byte{2, 24, 0, 0}) },
		"a route with half a body":            func() (int, []byte) { return entry(1, way[:8]) },
		"an address that names none":          func() (int, []byte) { return entry(0, fixed) },
		"an address of three bytes":           func() (int, []byte) { return entry(0, with(fixed, value(2, []byte{9, 9, 9}))) },
		"an address of sixteen":               func() (int, []byte) { return entry(0, with(fixed, value(2, ip("9.9.9.9")), value(1, ip("fd00::1")))) },
		"a range of 33 bits":                  func() (int, []byte) { return entry(0, with([]byte{2, 33, 0, 0, 7, 0, 0, 0}, value(2, ip("9.9.9.9")))) },
		"a value that is longer":              func() (int, []byte) { return entry(0, with(fixed, longer(0, 1, value(2, ip("9.9.9.9"))))) },
		"a value that is shorter than itself": func() (int, []byte) { return entry(0, with(fixed, value(2, ip("9.9.9.9")), []byte{3, 0, 3, 0})) },
		"half a value":                        func() (int, []byte) { return entry(0, with(fixed, value(2, ip("9.9.9.9")), []byte{4, 0})) },
		"a route that does not say where":     func() (int, []byte) { return entry(1, way) },
		"a rule that does not say where":      func() (int, []byte) { return entry(2, way) },
		"a rule that does not say whence":     func() (int, []byte) { return entry(2, []byte{2, 0, 24, 0, 254, 0, 0, 1, 0, 0, 0, 0}) },
		"a router of no address":              func() (int, []byte) { return entry(1, with(way, value(1, ip("9.0.0.0")), value(5, nil))) },
		"a next hop by no address":            func() (int, []byte) { return entry(3, nextHop(10, value(6, nil))) },
		"one of several routers has what follows": func() (int, []byte) {
			return entry(1, with(way, longer(4, 8, among("9.0.0.1")), value(1, ip("9.0.0.0"))))
		},
		"one of them is shorter than itself": func() (int, []byte) {
			return entry(1, with(way, value(1, ip("9.0.0.0")), value(9, []byte{4, 0, 0, 0, 0, 0, 0, 0})))
		},
		"half of one of several routers": func() (int, []byte) {
			return entry(1, with(way, value(1, ip("9.0.0.0")), value(9, []byte{8, 0, 0, 0})))
		},
		"one of them has a value cut": func() (int, []byte) {
			return entry(1, with(way, value(1, ip("9.0.0.0")), longer(12, 1, among("9.0.0.1"))))
		},
		"an entry of another list": func() (int, []byte) { return 0, said(24, 2, 1, route(unicast, 254, "9.0.0.0/8")) },
	} {
		t.Run(name, func(t *testing.T) {
			list, text := make()
			a := answer[named]{list: lists[list], sequence: 1}
			if last, err := a.take(text); last || err == nil {
				t.Errorf("it is taken, and gives %v", a.found)
			}
		})
	}
}

// FuzzAnswer: whatever comes stops nothing, and each range that is read is one that can be
// closed.
func FuzzAnswer(f *testing.F) {
	for i, whole := range parts() {
		f.Add(uint8(i), whole)
	}
	f.Fuzz(func(t *testing.T, list uint8, text []byte) {
		a := answer[named]{list: lists[int(list)%len(lists)], sequence: 1}
		if last, err := a.take(text); !last || err != nil {
			return
		}
		n := gather(a.found)
		for _, one := range slices.Concat(n.Own, n.Others) {
			if err := egress.CheckRange(one); err != nil {
				t.Error(err)
			}
		}
	})
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

func TestEachRangeThatTheKernelNamesIsRead(t *testing.T) {
	for name, test := range map[string]struct {
		kernel      kernel
		own, others []string
	}{
		"the address of an interface": {kernel{addresses: [][]byte{held("51.15.7.9", "51.15.7.9/24")}},
			[]string{"51.15.7.9/32"}, []string{"51.15.7.0/24"}},
		"a second address of it": {kernel{addresses: [][]byte{held("51.15.7.9", "51.15.7.9/24"), held("51.15.7.7", "51.15.7.7/24"), held("9.9.9.9", "9.9.9.9/16")}},
			[]string{"9.9.9.9/32", "51.15.7.7/32", "51.15.7.9/32"}, []string{"9.9.0.0/16", "51.15.7.0/24"}},
		"an address with no range": {kernel{addresses: [][]byte{held("51.15.7.9", "51.15.7.9/32")}},
			[]string{"51.15.7.9/32"}, []string{"51.15.7.9/32"}},
		"the other end of a link": {kernel{addresses: [][]byte{held("51.15.7.9", "52.0.0.1/32")}},
			[]string{"51.15.7.9/32"}, []string{"52.0.0.1/32"}},
		"the network of the other end": {kernel{addresses: [][]byte{held("51.15.7.9", "52.0.0.1/24")}},
			[]string{"51.15.7.9/32"}, []string{"52.0.0.0/24"}},
		"an address that does not say whose it is": {kernel{addresses: [][]byte{with([]byte{2, 24, 0, 0, 7, 0, 0, 0}, value(1, ip("51.15.7.9")))}},
			[]string{"51.15.7.9/32"}, []string{"51.15.7.0/24"}},
		"an address that names no other end": {kernel{addresses: [][]byte{with([]byte{2, 24, 0, 0, 7, 0, 0, 0}, value(2, ip("51.15.7.9")))}},
			[]string{"51.15.7.9/32"}, []string{"51.15.7.0/24"}},
		"an address in every range": {kernel{addresses: [][]byte{held("51.15.7.9", "51.15.7.9/0")}},
			[]string{"51.15.7.9/32"}, nil},
		"a network behind a router, and the router": {kernel{routes: [][]byte{route(unicast, 254, "25.0.0.0/8", by("51.15.7.1"))}},
			nil, []string{"25.0.0.0/8", "51.15.7.1/32"}},
		"the tables of a VRF, of a VPN and of a rule": {kernel{routes: [][]byte{route(unicast, 10, "25.0.0.0/8"), route(unicast, 52, "26.0.0.5/32"), route(unicast, 51820, "27.0.0.0/8")}},
			nil, []string{"25.0.0.0/8", "26.0.0.5/32", "27.0.0.0/8"}},
		"what a rule sends to a table": {kernel{routes: [][]byte{route(unicast, 51820, "0.0.0.0/0")}, rules: [][]byte{rule(51820, 0, "25.0.0.0/8"), rule(254, 2, "26.0.0.0/8"), rule(254, 0, "0.0.0.0/0")}},
			nil, []string{"25.0.0.0/8", "26.0.0.0/8"}},
		"where a rule says that it comes from": {kernel{routes: [][]byte{route(unicast, 100, "0.0.0.0/0")}, rules: [][]byte{ruleFrom("25.0.0.0/8", 100), ruleFrom("51.15.7.9/32", 100), ruleFrom("0.0.0.0/0", 100)}},
			nil, []string{"25.0.0.0/8", "51.15.7.9/32"}},
		"what the machine answers with no address there": {kernel{routes: [][]byte{route(local, 255, "25.0.0.0/24")}},
			[]string{"25.0.0.0/24"}, nil},
		"where it hears all its neighbours": {kernel{routes: [][]byte{route(broadcast, 255, "51.15.7.255/32")}},
			[]string{"51.15.7.255/32"}, nil},
		"what goes nowhere": {kernel{routes: [][]byte{route(blackhole, 254, "25.0.0.0/8"), route(unreachable, 254, "26.0.0.0/8"), route(prohibit, 254, "27.0.0.0/8"), route(throw, 52, "28.0.0.0/8"), route(99, 254, "29.0.0.0/8")}},
			nil, []string{"25.0.0.0/8", "26.0.0.0/8", "27.0.0.0/8", "28.0.0.0/8", "29.0.0.0/8"}},
		"the router of a default route": {kernel{routes: [][]byte{route(unicast, 254, "0.0.0.0/0", by("51.15.7.1"))}},
			nil, []string{"51.15.7.1/32"}},
		"several routers of one route": {kernel{routes: [][]byte{route(unicast, 254, "25.0.0.0/8", among("51.15.7.1", "52.0.0.1"))}},
			nil, []string{"25.0.0.0/8", "51.15.7.1/32", "52.0.0.1/32"}},
		"the router of a next hop that routes share": {kernel{routes: [][]byte{route(unicast, 254, "0.0.0.0/0", value(30, number(10)))}, nextHops: [][]byte{nextHop(10, value(5, number(7)), value(6, ip("52.0.0.1"))), nextHop(11, value(5, number(7)))}},
			nil, []string{"52.0.0.1/32"}},
		"a value with the marks of its form": {kernel{routes: [][]byte{route(unicast, 254, "25.0.0.0/8", value(0xc009, eachOf([]string{"51.15.7.1"})))}},
			nil, []string{"25.0.0.0/8", "51.15.7.1/32"}},
		"a route whose link has no carrier, and that a card takes over": {kernel{routes: [][]byte{way(unicast, 254, 0x4010, "25.0.0.0/8")}},
			nil, []string{"25.0.0.0/8"}},
		"what the kernel remembers of the internet": {kernel{routes: [][]byte{way(unicast, 254, 0x200, "140.82.112.3/32", by("51.15.7.1"))}},
			nil, nil},
		"IPv6, and a family that has no name here": {kernel{addresses: [][]byte{with([]byte{10, 64, 0, 0, 7, 0, 0, 0}, value(1, ip("fd00::7")))}, routes: [][]byte{with([]byte{10, 64, 0, 0, 254, 3, 0, 1, 0, 0, 0, 0}, value(1, ip("fd01::"))), with([]byte{28, 20, 0, 0, 254, 3, 0, 1, 0, 0, 0, 0}, value(1, ip("25.0.0.0")))}},
			nil, nil},
		"the same from several places": {kernel{addresses: [][]byte{held("51.15.7.9", "51.15.7.9/24")}, routes: [][]byte{route(unicast, 254, "51.15.7.0/24"), route(unicast, 254, "51.15.0.0/16"), route(unicast, 100, "51.15.7.0/24"), route(local, 255, "51.15.7.9/32")}},
			[]string{"51.15.7.9/32"}, []string{"51.15.0.0/16", "51.15.7.0/24"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := read(t.Context(), test.kernel.open)
			if want := (Networks{Own: ranges(test.own...), Others: ranges(test.others...)}); err != nil || !got.equal(want) {
				t.Errorf("it reads %v, %v, and not %v", got, err, want)
			}
			if !test.kernel.opened[0].closed {
				t.Error("the socket stays open")
			}
		})
	}
}

// machine is a kernel that names a range in each list. Its first next hop has no router, and so
// names none.
func machine() *kernel {
	return &kernel{
		addresses: [][]byte{held("51.15.7.9", "51.15.7.9/24")},
		routes:    [][]byte{route(unicast, 254, "25.0.0.0/8")},
		rules:     [][]byte{rule(100, 0, "26.0.0.0/8")},
		nextHops:  [][]byte{nextHop(11, value(5, number(7))), nextHop(10, value(6, ip("52.0.0.1")))},
	}
}

var ofMachine = Networks{Own: ranges("51.15.7.9/32"), Others: ranges("25.0.0.0/8", "26.0.0.0/8", "51.15.7.0/24", "52.0.0.1/32")}

// TestWhatIsNoAnswerIsPassedOver, and the answer is whole all the same.
func TestWhatIsNoAnswerIsPassedOver(t *testing.T) {
	stranger := with([]byte{2, 24, 0, 0, 7, 0, 0, 0}, value(1, ip("99.0.0.1")))
	for name, before := range map[string]func(sequence, former uint32) part{
		"the answer to another question":      func(sequence, _ uint32) part { return part{text: said(20, 0x12, sequence-1, stranger)} },
		"the end of another answer":           func(sequence, _ uint32) part { return part{text: said(3, 2, sequence+1, number(0))} },
		"the end of the former answer, again": func(_, former uint32) part { return part{text: said(3, 2, former, number(0))} },
		"the refusal of another":              func(sequence, _ uint32) part { return part{text: said(2, 0, sequence-1, number(-1))} },
		"the word that says nothing":          func(sequence, _ uint32) part { return part{text: said(1, 0, sequence, nil)} },
		"the word that the question came": func(sequence, _ uint32) part {
			return part{text: said(2, 0, sequence, append(number(0), make([]byte, 16)...))}
		},
		"another program": func(sequence, _ uint32) part { return part{text: said(3, 2, sequence, number(0)), sender: 77} },
		"a cut part of another program": func(sequence, _ uint32) part {
			return part{text: said(20, 2, sequence, stranger)[:20], sender: 77, cut: true}
		},
	} {
		t.Run(name, func(t *testing.T) {
			k := machine()
			former := uint32(0)
			k.say = func(_ int, sequence uint32, whole []part) []part {
				said := append([]part{before(sequence, former)}, whole...)
				former = sequence
				return said
			}
			if got, err := read(t.Context(), k.open); err != nil || !got.equal(ofMachine) {
				t.Errorf("it reads %v, %v", got, err)
			}
		})
	}
}

// TestHalfAnAnswerIsAnError, in each of the lists.
func TestHalfAnAnswerIsAnError(t *testing.T) {
	for name, test := range map[string]struct {
		say  func(sequence uint32, whole []part) []part
		want string
	}{
		"it is refused": {func(sequence uint32, _ []part) []part {
			return []part{{text: said(2, 0, sequence, append(number(-int32(syscall.ENOENT)), make([]byte, 16)...))}}
		}, syscall.ENOENT.Error()},
		"it is refused after it began": {func(sequence uint32, whole []part) []part {
			return []part{whole[0], {text: said(2, 0, sequence, number(-int32(syscall.EAFNOSUPPORT)))}}
		}, syscall.EAFNOSUPPORT.Error()},
		"it fails in the middle and says so at the end": {func(sequence uint32, whole []part) []part {
			return []part{whole[0], {text: said(3, 2, sequence, number(-int32(syscall.ENOENT)))}}
		}, syscall.ENOENT.Error()},
		"it does not say how it ended": {func(sequence uint32, whole []part) []part {
			return []part{whole[0], {text: said(3, 2, sequence, nil)}}
		}, "does not say how it ended"},
		"some of it was lost by the kernel": {func(sequence uint32, whole []part) []part {
			return []part{{text: said(4, 0, sequence, nil)}, whole[1]}
		}, "no answer"},
		"a part is cut where a message ends": {func(_ uint32, whole []part) []part {
			return []part{{text: whole[0].text, cut: true}, whole[1]}
		}, "lost"},
		"a message is cut": {func(_ uint32, whole []part) []part {
			return []part{{text: whole[0].text[:len(whole[0].text)-8]}, whole[1]}
		}, "says that it has"},
		"it never ends": {func(_ uint32, whole []part) []part { return whole[:1] }, "did not end its answer in 10s"},
		"it changes each time that it is read": {func(_ uint32, whole []part) []part {
			order.PutUint16(whole[1].text[6:], 0x12)
			return whole
		}, "during each of 10 readings"},
	} {
		for i, of := range []string{"addresses", "routes", "rules", "next hops"} {
			t.Run(name+"/"+of, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					k := machine()
					k.say = func(list int, sequence uint32, whole []part) []part {
						if list != i {
							return whole
						}
						return test.say(sequence, whole)
					}
					got, err := read(t.Context(), k.open)
					if err == nil || !strings.Contains(err.Error(), test.want) || !got.equal(Networks{}) {
						t.Errorf("it reads %v, %v", got, err)
					}
				})
			})
		}
	}
}

// TestAnInterruptedListIsReadAgain, whatever part has the mark of it. It lacks an address
// twice in the same way, so that nothing but the mark tells.
func TestAnInterruptedListIsReadAgain(t *testing.T) {
	want := Networks{Own: ranges("25.0.0.7/32", "26.0.0.7/32"), Others: ranges("25.0.0.0/8", "26.0.0.0/8")}
	for marked := range 2 {
		k := &kernel{addresses: [][]byte{held("25.0.0.7", "25.0.0.7/8"), held("26.0.0.7", "26.0.0.7/8")}}
		asked := 0
		k.say = func(list int, _ uint32, whole []part) []part {
			if list == 0 {
				asked++
			}
			if list != 0 || asked > 2 {
				return whole
			}
			less := []part{whole[0], whole[2]}
			order.PutUint16(less[marked].text[6:], 0x12)
			return less
		}
		if got, err := read(t.Context(), k.open); err != nil || !got.equal(want) {
			t.Errorf("with the mark in part %d it reads %v, %v", marked, got, err)
		}
	}
}

// TestTwoReadingsCountWhenNothingIsBetweenThem: the same address is missing before and after
// a list that was interrupted.
func TestTwoReadingsCountWhenNothingIsBetweenThem(t *testing.T) {
	k, asked := machine(), 0
	k.say = func(list int, _ uint32, whole []part) []part {
		if list != 0 {
			return whole
		}
		switch asked++; asked {
		case 1, 3:
			return whole[1:]
		case 2:
			order.PutUint16(whole[1].text[6:], 0x12)
		}
		return whole
	}
	if got, err := read(t.Context(), k.open); err != nil || !got.equal(ofMachine) {
		t.Errorf("it reads %v, %v", got, err)
	}
}

// TestANetworkThatChangesItsListIsFound: it goes from the routes to the addresses once those
// were read, and so it is in neither list, though the machine was on it all the time.
func TestANetworkThatChangesItsListIsFound(t *testing.T) {
	for question := 1; question <= 2*len(lists); question++ {
		k := &kernel{routes: [][]byte{route(unicast, 254, "25.0.0.0/24")}}
		k.asked = func(now int) {
			if now == question {
				k.routes, k.addresses = nil, [][]byte{held("25.0.0.7", "25.0.0.7/24")}
			}
		}
		got, err := read(t.Context(), k.open)
		if err != nil || len(got.Others) != 1 || got.Others[0] != ranges("25.0.0.0/24")[0] {
			t.Errorf("when it goes before question %d it reads %v, %v", question, got, err)
		}
	}
}

func TestNetworksThatNeverRestAreAnError(t *testing.T) {
	k := machine()
	k.asked = func(question int) {
		k.addresses = [][]byte{held("51.15.7.9", "51.15.7.9/24"), held(fmt.Sprintf("10.0.0.%d", 1+question/len(lists)%2), "10.0.0.0/24")}
	}
	if got, err := read(t.Context(), k.open); err == nil || !got.equal(Networks{}) {
		t.Errorf("it reads %v", got)
	}
}

func TestAReadingEndsWithItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		k := machine()
		k.say = func(int, uint32, []part) []part { return nil }
		ended := make(chan error)
		go func() {
			_, err := read(ctx, k.open)
			ended <- err
		}()
		synctest.Wait()
		cancel()
		select {
		case err := <-ended:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("it ends with %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("it goes on")
		}
	})
}

// TestAKernelWithNoRulesIsRead, or with no next hops: it was built without them, and says so in
// one of two forms. That it has no other list is an error.
func TestAKernelWithNoRulesIsRead(t *testing.T) {
	want := map[int]Networks{
		2: {Own: ranges("51.15.7.9/32"), Others: ranges("25.0.0.0/8", "51.15.7.0/24", "52.0.0.1/32")},
		3: {Own: ranges("51.15.7.9/32"), Others: ranges("25.0.0.0/8", "26.0.0.0/8", "51.15.7.0/24")},
	}
	for _, kind := range []uint16{2, 3} {
		for _, why := range []syscall.Errno{syscall.EAFNOSUPPORT, syscall.EOPNOTSUPP} {
			for missing := range lists {
				k := machine()
				k.say = func(list int, sequence uint32, whole []part) []part {
					if list != missing {
						return whole
					}
					return []part{{text: said(kind, 0, sequence, number(-int32(why)))}}
				}
				got, err := read(t.Context(), k.open)
				whole, optional := want[missing]
				if optional && (err != nil || !got.equal(whole)) {
					t.Errorf("with no %s it reads %v, %v", lists[missing].name, got, err)
				}
				if !optional && !errors.Is(err, why) {
					t.Errorf("with no %s it reads %v, %v", lists[missing].name, got, err)
				}
			}
		}
	}
}

// TestAReadingHearsNoNews: the news that are lost meanwhile are nothing to it.
func TestAReadingHearsNoNews(t *testing.T) {
	k := machine()
	k.asked = func(int) {
		for group := range 32 {
			k.tell(group+1, heard{err: syscall.ENOBUFS})
		}
	}
	if got, err := read(t.Context(), k.open); err != nil || !got.equal(ofMachine) {
		t.Errorf("it reads %v, %v", got, err)
	}
}

// TestAQuestionThatIsNotSentIsAnError at once: nobody waits for its answer.
func TestAQuestionThatIsNotSentIsAnError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		if _, err := read(t.Context(), (&kernel{refuses: syscall.EPERM}).open); !errors.Is(err, syscall.EPERM) {
			t.Errorf("it ends with %v", err)
		}
	})
}

func TestASocketThatIsRefusedIsAnError(t *testing.T) {
	refused := func(context.Context, uint32) (socket, error) { return nil, syscall.EPERM }
	if _, err := read(t.Context(), refused); !errors.Is(err, syscall.EPERM) {
		t.Errorf("a reading ends with %v", err)
	}
	if err := hear(t.Context(), refused, func() { t.Error("it says that it listens") }); !errors.Is(err, syscall.EPERM) {
		t.Errorf("the news end with %v", err)
	}
}

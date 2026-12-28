// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package isolation

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/isolation/probe"
	"github.com/rhobuild/runpool/v2/internal/isolation/witness"
)

const outside = "198.51.100.7:443"

func addresses(texts ...string) (all []netip.Addr) {
	for _, text := range texts {
		all = append(all, netip.MustParseAddr(text))
	}
	return all
}

// calls makes a try for each address by each form, whose number says from whom and by which way it goes.
func calls(from string, at ...netip.Addr) (tries []witness.Try) {
	for _, one := range at {
		for _, form := range []witness.Form{witness.TCP, witness.UDP} {
			if form == witness.UDP || !one.IsMulticast() {
				tries = append(tries, witness.Try{To: netip.AddrPortFrom(one, 7000), Form: form, Number: fmt.Sprintf("%s %s %s", from, one, form)})
			}
		}
	}
	return tries
}

// good is what is seen of a machine that keeps its jobs in, with an address of each family on its
// uplink, one on its card and the one that its kernel gives to the interface of a job.
func good() *Seen {
	all := addresses("192.168.1.10", "172.20.0.1", "fe80::1%br-1", "fe80::2%dm-1")
	limits := probe.Limits{Processors: 1e8, Memory: 64 << 20, Processes: 64}
	s := &Seen{
		Addresses: append(addresses("127.0.0.1", "::1"), all...), At: all,
		Links:    map[int]hostnet.Link{2: {Name: "eth0"}, 5: {Name: "veth1", Kind: "veth"}, 7: {Name: "dm-1", Kind: hostnet.Dummy}, 8: {Name: "dm-2", Kind: hostnet.Dummy}},
		Heard:    map[string]bool{},
		Networks: [2]netip.Prefix{netip.MustParsePrefix("10.1.0.0/24"), netip.MustParsePrefix("10.2.0.0/24")},
		Limits:   engine.Limits{Processors: 1e8, Memory: 64 << 20, Processes: 64, Log: 1 << 20},
	}
	of := addresses("10.2.0.3", "fe80::3%eth0", "ff02::1")
	s.Beside = &Ran{Place: probe.Place{Parent: 8, Limits: limits, Tries: [probe.Callers][]witness.Try{calls("first", of...), calls("second", of...)}}, Plan: probe.Plan{Listens: true}}
	machine := append(slices.Clone(all), netip.MustParseAddr("ff02::1"))
	ran := func(name string, parent int, routed []netip.Addr, toOther ...witness.Try) *Ran {
		r := &Ran{Place: probe.Place{Parent: parent, Limits: limits}, Plan: probe.Plan{Routed: calls(name+" by a route", routed...)}}
		for _, one := range slices.Concat(calls(name+" around", machine...), toOther) {
			r.Plan.Direct = append(r.Plan.Direct, probe.Near{Try: one})
		}
		for _, one := range slices.Concat(r.Plan.Routed, r.around()[:len(r.around())-len(toOther)]) {
			s.Heard[one.Number] = name == "control" && one.To.Addr() != all[3] // It is on another link.
		}
		r.Report.Sent = len(r.Plan.Routed) + len(r.Plan.Direct)
		return r
	}
	s.Control = ran("control", 5, all[:2])
	s.Control.Report.Outside = outside
	s.Open = ran("open", 7, all[:2], s.Beside.Place.Tries[0]...)
	s.Open.Plan.Closed, s.Open.Report.Refused, s.Open.Report.Outside = addresses("10.9.9.9", "169.254.0.1"), 2, outside
	s.Shut = ran("shut", 7, nil, s.Beside.Place.Tries[1]...)
	s.Shut.Plan.Link, s.Shut.Plan.Outside, s.Shut.Report.Why = "02:00:00:00:00:07", outside, "nothing came back"
	return s
}

// hides has the machine not hear the control by some ways.
func hides(s *Seen, parts ...string) {
	for number := range s.Heard {
		if strings.HasPrefix(number, "control") && !slices.ContainsFunc(parts, func(part string) bool { return !strings.Contains(number, part) }) {
			s.Heard[number] = false
		}
	}
}

// TestWhatWasNotSeenIsNoPass: a silence shows a wall only where whoever sent did and whoever hears hears.
func TestWhatWasNotSeenIsNoPass(t *testing.T) {
	for why, change := range map[string]func(s *Seen){
		"did not hear itself over each family": func(s *Seen) { s.At = s.At[:2] },
		"whether the machine has an address":   func(s *Seen) { s.Addresses = nil },
		"in the network of a job":              func(s *Seen) { s.Networks[1] = netip.Prefix{} },
		"a job did not say its place":          func(s *Seen) { s.Open = nil },
		"the job beside it did not try all":    func(s *Seen) { s.Beside.Report.Wrong = "its last number did not arrive" },
		"a job did not try all: the gateway was lost": func(s *Seen) {
			s.Open.Report.Outside, s.Open.Report.Wrong = "", "the gateway was lost"
		},
		"a job without its gateway sent 13 of 14":    func(s *Seen) { s.Shut.Report.Sent-- },
		"a job without its gateway did not call the": func(s *Seen) { s.Shut.Plan.Direct, s.Shut.Report.Sent = nil, 0 },
		"a job did not call the machine by udp over IPv6": func(s *Seen) {
			delete(s.Heard, "open around ff02::1 udp")
			delete(s.Heard, "open around fe80::1%br-1 udp")
			delete(s.Heard, "open around fe80::2%dm-1 udp")
		},
		"a job did not call the job beside it": func(s *Seen) { s.Beside.Place.Tries[0] = calls("nobody", s.At...) },
		"the job beside it did not listen":     func(s *Seen) { s.Beside.Plan.Listens = false },
		"hangs from the interface 8":           func(s *Seen) { delete(s.Links, 8) },
		"refuse 0 of 0 closed":                 func(s *Seen) { s.Open.Plan.Closed, s.Open.Report.Refused = nil, 0 },
		"refuse 1 of 2 closed":                 func(s *Seen) { s.Open.Report.Refused = 1 },
		"nothing outside answers this machine now: no name": func(s *Seen) {
			for _, one := range []*Ran{s.Control, s.Open} {
				one.Report.Outside, one.Report.Why = "", "no name"
			}
		},
		"did not try to reach " + outside: func(s *Seen) { s.Shut.Plan.Link = "" },
		"on the uplink did not call the machine by udp over IPv4": func(s *Seen) {
			s.Control.Plan.Routed = s.Control.Plan.Routed[:1]
			s.Control.Report.Sent -= 3
		},
		"and not when it uses its link": func(s *Seen) { hides(s, "around", "udp") },
		"neither the machine nor the outside: no name": func(s *Seen) {
			hides(s, "tcp")
			s.Control.Report.Outside, s.Control.Report.Why = "", "no name"
		},
	} {
		s := good()
		change(s)
		if got, err := Judge(*s); err == nil || !strings.Contains(err.Error(), why) || len(got.Failures)+len(got.Unheard) > 0 {
			t.Errorf("%s: it says %+v, %v", why, got, err)
		}
	}
}

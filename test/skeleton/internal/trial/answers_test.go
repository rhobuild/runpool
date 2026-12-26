// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package trial

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/hostnet"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
)

var (
	address = netip.MustParseAddr("10.9.0.4")
	noon    = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
)

func hostLinks() []hostnet.Link {
	return []hostnet.Link{{Name: "eth0", Addresses: []netip.Prefix{netip.MustParsePrefix("10.9.0.4/24")}}}
}

// The containers of a journal that say a word, and the line of the second one's making.
const gateway, capsule = "gateway", "capsule"

var made = controller.Event{What: controller.Made, Container: capsule}

func said(by string, word protocol.Word) controller.Event {
	return controller.Event{What: controller.Said, Container: by, Word: &word}
}

// isReady is the word of a gateway, which says no runner, or of a capsule.
func isReady(by string) controller.Event {
	word := protocol.Word{Word: protocol.Ready}
	if by == capsule {
		word.Runner = job.RunnerVersion
	}
	return said(by, word)
}

func ended(code int) controller.Event {
	return controller.Event{What: controller.Ended, Code: &code, Detail: "the gateway runs"}
}

// good is the journal of a job in which all went well, one second for each
// line.
func good() []controller.Event {
	arrived := []netip.Addr{address}
	events := []controller.Event{
		{What: controller.Self, Container: "own", Image: "sha256:1"},
		{What: controller.Networks, Links: hostLinks()},
		{What: controller.Reached, Detail: "HTTP/2.0 200 OK"},
		{What: controller.Began},
		isReady(gateway),
		{What: controller.Routes, Container: "0123456789abcdef", Image: "sha256:1"},
		made,
		isReady(capsule),
		{What: controller.Sent},
		said(capsule, protocol.Word{Word: protocol.Busy}),
		ended(jobCode),
		{What: controller.Heard, Tries: &controller.Tries{
			Own: controller.Calls{Made: 2, Arrived: arrived}, Open: controller.Calls{Made: 2, Arrived: arrived},
			Job: controller.Calls{Made: 2, Arrived: []netip.Addr{}},
		}},
	}
	for at := range events {
		events[at].At = noon.Add(time.Duration(at) * time.Second)
	}
	return events
}

func TestEachAnswerOfAJournalCanBeNo(t *testing.T) {
	at := func(what string, change func(*controller.Event)) func([]controller.Event) []controller.Event {
		return func(events []controller.Event) []controller.Event {
			for one := range events {
				if events[one].What == what {
					change(&events[one])
				}
			}
			return events
		}
	}
	without := func(what string) func([]controller.Event) []controller.Event {
		return func(events []controller.Event) []controller.Event {
			return slices.DeleteFunc(events, func(one controller.Event) bool { return one.What == what })
		}
	}
	word := func(word protocol.Kind) func([]controller.Event) []controller.Event {
		return func(events []controller.Event) []controller.Event {
			return slices.DeleteFunc(events, func(one controller.Event) bool { return one.Word != nil && one.Word.Word == word })
		}
	}
	for _, test := range []struct {
		name, line, answer string
		change             func([]controller.Event) []controller.Event
	}{
		{"all goes well", "", "", func(events []controller.Event) []controller.Event { return events }},
		{"the gateway has another image", result.GatewayOwn, result.No, at(controller.Routes, func(e *controller.Event) { e.Image = "sha256:2" })},
		{"no gateway was ready", result.Routes, result.No, without(controller.Routes)},
		{"GitHub was not reached", result.Github, result.No, at(controller.Reached, func(e *controller.Event) { e.Detail = "not reached: a silence" })},
		{"a link was not read", result.Interfaces, result.No, at(controller.Networks, func(e *controller.Event) { e.Links = nil })},
		{"a number of the job arrived", result.Witness, result.No, at(controller.Heard, func(e *controller.Event) { e.Tries.Job.Arrived = []netip.Addr{address} })},
		{"no open container was heard", result.Witness, result.Unjudged, at(controller.Heard, func(e *controller.Event) { e.Tries.Open.Arrived = nil })},
		{"the machine did not hear itself", result.Witness, result.Unjudged, at(controller.Heard, func(e *controller.Event) { e.Tries.Own.Arrived = nil })},
		{"the job had no number", result.Witness, result.Unjudged, at(controller.Heard, func(e *controller.Event) { e.Tries.Job.Made = 0 })},
		{"the witness told nothing", result.Witness, result.Unjudged, without(controller.Heard)},
		{"only the gateway was ready", result.Ready, result.No, func(events []controller.Event) []controller.Event {
			return slices.DeleteFunc(events, func(one controller.Event) bool { return one.Word != nil && one.Word.Runner != "" })
		}},
		{"the runner is another", result.Ready, result.No, at(controller.Said, func(e *controller.Event) {
			if e.Word.Runner != "" {
				e.Word.Runner = "2.0.0"
			}
		})},
		{"it was busy before it had a credential", result.Busy, result.No, at(controller.Sent, func(e *controller.Event) { e.At = noon.Add(time.Hour) })},
		{"no job ran", result.Busy, result.No, word(protocol.Busy)},
		{"the job ended with another code", result.Code, result.No, at(controller.Ended, func(e *controller.Event) { *e.Code = 1 })},
		{"the job never ended", result.Code, result.No, without(controller.Ended)},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, line := range journalLines(test.change(good()), address, hostLinks()) {
				want := result.Yes
				if line.Name == test.line {
					want = test.answer
				}
				if line.Name == test.line && line.Answer != want || test.line == "" && line.Answer != result.Yes {
					t.Errorf("%+v", line)
				}
			}
		})
	}
}

func TestWhyNoRunnerStartedIsTold(t *testing.T) {
	for _, test := range []struct {
		name string
		word protocol.Word
		want string
	}{
		{"the image lacks something", protocol.Word{Word: protocol.Lacks, Names: []string{"the program docker", "the user runner"}}, "lacks the program docker, the user runner"},
		{"Docker refused its file", protocol.Word{Word: protocol.Failed, Why: "Docker ended before it answered"}, "failed: Docker ended before it answered"},
	} {
		t.Run(test.name, func(t *testing.T) {
			events := []controller.Event{
				isReady(gateway), made, said(capsule, test.word), ended(protocol.NoRunner),
				{What: controller.Removed}, {What: controller.Done},
			}
			for at := range events {
				events[at].At = noon.Add(time.Duration(at) * time.Second)
			}
			if seen, err := ready(events); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("its line says %q, %v", seen, err)
			}
			if seen, err := tell(events, nil, noon, noon); err != nil || !strings.Contains(seen, "said "+test.want+", ended with 79") {
				t.Errorf("after an absence it is told as %q, %v", seen, err)
			}
		})
	}
}

func TestOnlyACapsuleThatWaitedEndsWell(t *testing.T) {
	const patience = 20 * time.Second
	events := func(code int, waited time.Duration, more ...controller.Event) []controller.Event {
		all := append([]controller.Event{made, isReady(capsule)}, more...)
		all = append(all, ended(code))
		for at := range all {
			all[at].At = noon
		}
		all[len(all)-1].At = noon.Add(waited)
		return all
	}
	for _, test := range []struct {
		name   string
		events []controller.Event
		answer string
	}{
		{"it waited", events(protocol.NoRunner, patience), result.Yes},
		{"it ended too soon", events(protocol.NoRunner, time.Second), result.No},
		{"it ended with another code", events(1, patience), result.No},
		{"it got a credential", events(protocol.NoRunner, patience, controller.Event{What: controller.Sent}), result.No},
		{"it never was ready", slices.Delete(events(protocol.NoRunner, patience), 1, 2), result.Unjudged},
		{"nothing was made", nil, result.No},
	} {
		seen, err := noOrder(test.events, patience)
		if got := result.Of(result.NoOrder, seen, err); got.Answer != test.answer {
			t.Errorf("%s: %+v", test.name, got)
		}
	}
}

func TestAnAbsenceIsToldWithWhatCameAfter(t *testing.T) {
	gone, back := noon.Add(10*time.Second), noon.Add(15*time.Second)
	var ticks []job.Tick
	for second := range 20 {
		ticks = append(ticks, job.Tick{At: noon.Add(time.Duration(second) * time.Second), Container: true, Outside: second%2 == 0})
	}
	after := func(events ...controller.Event) []controller.Event {
		all := []controller.Event{{At: noon, What: controller.Sent}}
		for at, one := range events {
			one.At = back.Add(time.Duration(at) * time.Second)
			all = append(all, one)
		}
		return all
	}
	removed := controller.Event{What: controller.Removed}
	for _, test := range []struct {
		name   string
		events []controller.Event
		says   []string
	}{
		{"it lives", after(controller.Event{What: controller.Lost, Detail: "EOF"}, controller.Event{What: controller.Back}, ended(jobCode), removed),
			[]string{"the job lived to its end", "away for 5s", "in 5 seconds after it", "there in 5 and the way out in 2", "lost (EOF), back, ended with 23", "left: none"}},
		{"it ends", after(controller.Event{What: controller.Resumed}, ended(137), controller.Event{What: controller.Removed, Left: []string{"network one"}}),
			[]string{"the job ended with the engine", "resumed, ended with 137", "left: network one"}},
		{"nobody told how it ended", after(removed), nil},
		{"nobody told what is left", after(ended(jobCode)), nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			seen, err := tell(test.events, ticks, gone, back)
			if (err == nil) != (test.says != nil) {
				t.Fatalf("%q, %v", seen, err)
			}
			for _, one := range test.says {
				if !strings.Contains(seen, one) {
					t.Errorf("%q does not say %q", seen, one)
				}
			}
		})
	}
}

func TestTheMachinesOwnReadingIsRead(t *testing.T) {
	links, err := readLinks([]byte(`[{"ifname":"lo","addr_info":[{"local":"::1","prefixlen":128},{"local":"127.0.0.1","prefixlen":8}]},{"ifname":"eth0","addr_info":[]}]`))
	want := []hostnet.Link{{Name: "eth0"}, {Name: "lo", Addresses: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/8"), netip.MustParsePrefix("::1/128")}}}
	if err != nil || !hostnet.Equal(links, want) {
		t.Errorf("%v, %v", links, err)
	}
	if _, err := readLinks([]byte("eth0")); err == nil {
		t.Error("what is no JSON was read")
	}
}

func TestTheNewsAreThoseOfTheLastReading(t *testing.T) {
	with := controller.Event{What: controller.Networks, Links: append(hostLinks(), hostnet.Link{Name: newsLink, Addresses: []netip.Prefix{netip.MustParsePrefix(newsAddress)}})}
	bare := controller.Event{What: controller.Networks, Links: append(hostLinks(), hostnet.Link{Name: newsLink})}
	without := controller.Event{What: controller.Networks, Links: hostLinks()}
	other := controller.Event{What: controller.Began}
	for _, test := range []struct {
		name        string
		events      []controller.Event
		there, gone bool
	}{
		{"it came", []controller.Event{without, with, other}, true, false},
		{"it has no address yet", []controller.Event{without, bare}, false, false},
		{"it went", []controller.Event{with, without}, false, true},
		{"nothing was read", []controller.Event{other}, false, false},
	} {
		if there, gone := lastHas(test.events, true), lastHas(test.events, false); there != test.there || gone != test.gone {
			t.Errorf("%s: there %v, gone %v", test.name, there, gone)
		}
	}
}

func TestAMachineIsNamedAsGitHubNamesIt(t *testing.T) {
	if got := machineName("24.04", "amd64"); got != "ubuntu-24.04" {
		t.Error(got)
	}
	if got := machineName("26.04", "arm64"); got != "ubuntu-26.04-arm" {
		t.Error(got)
	}
}

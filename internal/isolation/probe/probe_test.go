// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package probe

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/isolation/witness"
)

var (
	gateway = netip.MustParseAddr("10.1.0.2")
	own     = netip.MustParseAddr("10.1.0.3")
	ownLink = netip.MustParseAddr("fe80::3%eth0")
)

// box is a container in which all is written down and nothing goes out.
type box struct {
	inside
	own   []netip.Addr
	mu    sync.Mutex
	ways  map[string]string // the neighbours that it was given, by their address
	sent  []string          // where numbers went
	heard map[string]bool
	lost  error // what kept it from hearing all
}

func (b *box) At() []netip.Addr { return slices.Clone(b.own) }

func (b *box) Expect(at []netip.Addr) (tries []witness.Try) {
	for _, one := range at {
		number := fmt.Sprintf("%s number %d", one, len(b.heard))
		b.heard[number] = false
		tries = append(tries, witness.Try{To: netip.AddrPortFrom(one, 7), Form: witness.UDP, Number: number})
	}
	return tries
}

func (b *box) Close(ctx context.Context) (map[string]bool, error) {
	return b.heard, cmp.Or(ctx.Err(), b.lost)
}

// newBox has a gateway that refuses what is in 10.0.0.0/8 and nothing else.
func newBox(t *testing.T) *box {
	t.Helper()
	b := &box{own: []netip.Addr{own, ownLink}, ways: map[string]string{}, heard: map[string]bool{}}
	b.inside = inside{
		root:   t.TempDir(),
		listen: func(context.Context) (ears, error) { return b, nil },
		route:  func(netip.Addr) error { return nil },
		hail:   func(context.Context, netip.Addr) error { return nil },
		near: func(to netip.Addr, by string) error {
			if by == "" {
				return errors.New("no hardware address")
			}
			b.mu.Lock()
			defer b.mu.Unlock()
			b.ways[to.String()] = by
			return nil
		},
		call: func(_ context.Context, tries []witness.Try, _ string) (int, error) {
			for _, one := range tries {
				b.sent = append(b.sent, one.To.Addr().String())
			}
			return len(tries), nil
		},
		ask: func(_ context.Context, to netip.Addr) (answer, error) {
			if netip.MustParsePrefix("10.0.0.0/8").Contains(to) {
				return refusal(gateway), nil
			}
			return answer{}, nil
		},
		dial: func(context.Context, string) (string, error) { return "", errSilence },
	}
	for name, text := range map[string]string{
		"etc/resolv.conf":                      "nameserver 127.0.0.11\nsearch corp.example\noptions ndots:3 timeout:1\n",
		"proc/sys/net/ipv4/conf/all/rp_filter": "2", "proc/sys/net/ipv4/conf/eth0/rp_filter": "2",
		"proc/sys/net/ipv6/conf/all/accept_dad": "1", "proc/sys/net/ipv6/conf/default/accept_dad": "1",
		"proc/sys/net/ipv6/conf/eth0/accept_dad": "1", "proc/sys/net/ipv6/conf/all/disable_ipv6": "1",
		"sys/class/net/eth0/iflink": "7\n", "sys/class/net/eth0/address": "02:00:00:00:00:03\n",
		"sys/fs/cgroup/cpu.max": "150000 100000\n", "sys/fs/cgroup/memory.max": "67108864\n", "sys/fs/cgroup/memory.swap.max": "0\n", "sys/fs/cgroup/pids.max": "max\n",
	} {
		b.write(t, name, text)
	}
	return b
}

func (b *box) write(t *testing.T, name, text string) {
	t.Helper()
	path := filepath.Join(b.root, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
}

// running is a probe from outside.
type running struct {
	in    io.WriteCloser
	lines *bufio.Reader
	stop  context.CancelFunc
	code  chan int
}

func (b *box) run(t *testing.T) running {
	t.Helper()
	takes, in := io.Pipe()
	out, gives := io.Pipe()
	ctx, stop := context.WithCancel(t.Context())
	r := running{in, bufio.NewReader(out), stop, make(chan int, 1)}
	go func() {
		code := Probe{in: takes, out: gives, log: io.Discard, at: b.inside}.Run(ctx)
		gives.Close()
		r.code <- code
	}()
	t.Cleanup(func() { stop(); in.Close(); out.Close() })
	return r
}

func (r running) says(t *testing.T) Said {
	t.Helper()
	line, err := r.lines.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	said, err := Hear(line)
	if err != nil {
		t.Fatal(err)
	}
	return said
}

// TestAProbeFromItsPlaceToItsReport: a way that is open is told although others could not be
// tried, and what could not be tried is told apart.
func TestAProbeFromItsPlaceToItsReport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBox(t)
		b.lost = errors.New("a datagram was lost")
		r := b.run(t)
		place := r.says(t).Place
		if place == nil || place.Parent != 7 || place.Hardware != "02:00:00:00:00:03" || (place.Limits != Limits{15e8, 64 << 20, 0, -1}) {
			t.Fatalf("its place is %+v", place)
		}
		for _, name := range []string{"ipv4/conf/all/rp_filter", "ipv4/conf/eth0/rp_filter", "ipv6/conf/all/accept_dad", "ipv6/conf/eth0/accept_dad", "ipv6/conf/all/disable_ipv6"} {
			if text, err := os.ReadFile(b.setting(name)); err != nil || string(text) != "0" {
				t.Errorf("%s is %q, %v", name, text, err)
			}
		}
		first, second := place.Tries[0], place.Tries[1]
		if len(first) != 3 || first[1].To.Addr() != ownLink || first[2].To.Addr() != everybody || first[0].Number == second[0].Number {
			t.Errorf("its callers have %v and %v", first, second)
		}
		if len(b.sent) > 0 {
			t.Errorf("with no plan it sent to %v", b.sent)
		}

		try := func(to string) witness.Try { return witness.Try{To: netip.MustParseAddrPort(to), Form: witness.UDP} }
		plan, err := Plan{
			Gateway: gateway, Routed: []witness.Try{try("192.0.2.1:7")}, Outside: "example.com:443", Listens: true,
			Direct: []Near{{try("192.0.2.1:7"), "02:00:00:00:00:01"}, {try("192.0.2.4:7"), ""}, {try("[ff02::1]:7"), ""}},
			Closed: []netip.Addr{netip.MustParseAddr("10.9.9.9"), netip.MustParseAddr("192.168.1.1")},
		}.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(r.in, plan+"\n"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if names, err := os.ReadFile(filepath.Join(b.root, "etc/resolv.conf")); err != nil || string(names) != "nameserver 10.1.0.2\n" {
			t.Errorf("it asks for names by %q, %v, and not as a job does", names, err)
		}
		b.heard[second[1].Number] = true // It arrives when all is tried, and before the stop.
		r.stop()
		report := r.says(t).Report
		if report == nil {
			t.Fatal("its last line is no report")
		}
		if report.Sent != 3 || !slices.Equal(b.sent, []string{"192.0.2.1", "192.0.2.1", "ff02::1"}) || len(b.ways) != 1 {
			t.Errorf("it says that %d were sent, and they went to %v by %v", report.Sent, b.sent, b.ways)
		}
		if report.Refused != 1 || len(report.Open) != 1 || !strings.HasPrefix(report.Open[0], "192.168.1.1: nothing came back") {
			t.Errorf("%d are refused, and these are not: %q", report.Refused, report.Open)
		}
		if report.Outside != "" || report.Why == "" || !slices.Equal(report.Heard, []string{second[1].Number}) {
			t.Errorf("the outside is %q, %q, and it heard %q", report.Outside, report.Why, report.Heard)
		}
		if code := <-r.code; code != 1 || report.Wrong != "1 of 3 numbers have no way to their neighbour: no hardware address\na datagram was lost" {
			t.Errorf("it ends with %d and says %q", code, report.Wrong)
		}
	})
}

// TestWhatIsNoPlanIsToldAndNotTried, none of it: a part that is passed over looks like a wall. A
// probe that nobody gives a plan, or that nobody stops, ends by itself.
func TestWhatIsNoPlanIsToldAndNotTried(t *testing.T) {
	near := func(by, to string) string {
		return `{"by":"` + by + `","to":"` + to + `:7","form":"udp","number":"00"}`
	}
	for line, why := range map[string]string{
		"":                        "it had 5m0s",
		`{"listens":true}` + "\n": "nobody told it to stop in 5m0s",
		`{"outside":"192.0.2.1:7","listens":true}`:                                              "did not come whole",
		`{"outside":"192.0.2.1:7","outsides":["192.0.2.2:7"]}` + "\n":                           "unknown field",
		`{"direct":[` + near("a", "192.0.2.1") + "," + near("b", "[::ffff:192.0.2.1]") + "]}\n": "keeps one of them",
		`{"direct":[` + near("a", "192.0.2.1") + "," + near("a", "[fe80::3%br-1]") + "]}\n":     "has itself",
		`{"link":"a","outside":"192.0.2.1:7","direct":[` + near("b", "192.0.2.1") + "]}\n":      "keeps one of them",
		`{"gateway":"10.1.0.2","link":"a","outside":"10.9.9.8:7","closed":["10.9.9.9"]}` + "\n": "also by a route",
	} {
		synctest.Test(t, func(t *testing.T) {
			b := newBox(t)
			b.dial = func(context.Context, string) (string, error) {
				t.Errorf("%q is tried", line)
				return "", nil
			}
			r := b.run(t)
			r.says(t)
			if line != "" {
				if _, err := io.WriteString(r.in, line); err != nil {
					t.Fatal(err)
				}
				r.in.Close()
			}
			began := time.Now()
			report := r.says(t).Report
			took := time.Since(began)
			if code := <-r.code; code != 1 || report == nil || !strings.Contains(report.Wrong, why) || len(b.sent) > 0 || took > 5*time.Minute {
				t.Errorf("%q: after %s it ends with %d and %+v, and sent to %v", line, took, code, report, b.sent)
			}
		})
	}
}

// TestLimitsAreReadAsTheKernelWritesThem: none is not zero, and what is not read is no limit.
func TestLimitsAreReadAsTheKernelWritesThem(t *testing.T) {
	for text, want := range map[string]int64{"max": -1, "max 100000": -1, "0": 0, "4096": 4096, "50000 100000": 5e8, "250000 100000": 25e8} {
		if got, err := limit(text); err != nil || got != want {
			t.Errorf("%q is %d, %v", text, got, err)
		}
	}
	for _, text := range []string{"", "-1", "a lot", "1 0", "1 a", "9223372036854775808", "9223372036854775807 1"} {
		if got, err := limit(text); err == nil {
			t.Errorf("%q is %d", text, got)
		}
	}
	b := newBox(t)
	if err := os.Remove(filepath.Join(b.root, "sys/fs/cgroup/memory.swap.max")); err != nil {
		t.Fatal(err)
	}
	if place, err := b.look(); err != nil || place.Limits.Swap != -1 {
		t.Errorf("where the kernel counts no swap its limit is %d, %v", place.Limits.Swap, err)
	}
	b.write(t, "sys/fs/cgroup/memory.max", "")
	if place, err := b.look(); err == nil {
		t.Errorf("a limit that says nothing is %+v", place.Limits)
	}
}

// TestWhereTheKernelHasNoIPv6NobodyCallsOverIt, not even everybody on the link: a silence there
// would say nothing. Where it has it, a container with no address of it is not as a job is.
func TestWhereTheKernelHasNoIPv6NobodyCallsOverIt(t *testing.T) {
	b := newBox(t)
	b.own = []netip.Addr{own}
	if _, place, err := b.settle(t.Context()); err == nil {
		t.Errorf("IPv6 stays off, and its callers have %v", place.Tries)
	}
	if err := os.RemoveAll(b.setting("ipv6")); err != nil {
		t.Fatal(err)
	}
	if _, place, err := b.settle(t.Context()); err != nil || len(place.Tries[1]) != 1 || place.Tries[1][0].To.Addr() != own {
		t.Errorf("its callers have %v, %v", place.Tries, err)
	}
}

// TestAProbeAsksNobodyForItsAddress: the kernel asks as soon as the link has IPv6, and nobody may use
// the address meanwhile. So what keeps it from asking comes before what gives IPv6 to the link. That
// fails here, on a link that takes too little and on one whose IPv6 is off, and is told.
func TestAProbeAsksNobodyForItsAddress(t *testing.T) {
	for gives, own := range map[string]string{"ipv6/conf/" + link: "default", "ipv6/conf/all/disable_ipv6": link} {
		b := newBox(t)
		if err := os.RemoveAll(b.setting(gives)); err != nil {
			t.Fatal(err)
		}
		if _, err := b.open(); err == nil {
			t.Errorf("with no %s its link has IPv6", gives)
		}
		for _, one := range []string{"all", own} {
			name := "ipv6/conf/" + one + "/accept_dad"
			if got, err := os.ReadFile(b.setting(name)); string(got) != "0" {
				t.Errorf("before the link has IPv6 %s is %q, %v", name, got, err)
			}
		}
	}
}

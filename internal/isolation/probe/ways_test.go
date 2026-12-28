// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"reflect"
	"syscall"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/isolation/witness"
)

var errGone = errors.New("the gateway is gone")

// TestOnlyTheWordOfTheGatewayIsARefusal: with any other answer a rule that is lost would pass for
// a wall. The first ten others are told, and then nobody is asked any more. Neither is a gateway
// that ends told as one that lets all through, nor a datagram that is lost as one that passed.
func TestOnlyTheWordOfTheGatewayIsARefusal(t *testing.T) {
	const all = 3 * atOnce
	other := netip.MustParseAddr("10.1.0.9")
	for name, test := range map[string]struct {
		first, second answer // to each address
		failed        error  // to every other address
		gone          bool   // the gateway, once it was asked
		refused       int
		open, wrong   string // what is told of each, and of the rest
	}{
		"the gateway refuses it":           {first: refusal(gateway), refused: all},
		"the first datagram is lost":       {second: refusal(gateway), refused: all},
		"another says the same":            {first: refusal(other), gone: true, open: "10.1.0.9 refused it, by ICMP 3/13"},
		"the gateway says something else":  {first: answer{by: gateway, kind: 3, code: 3}, open: "10.1.0.2 refused it, by ICMP 3/3"},
		"nobody says anything":             {open: "nothing came back in 2s"},
		"whoever has the address answered": {second: answer{came: true}, open: "it answered"},
		"the gateway ends":                 {gone: true, wrong: "of 384 of 384 closed addresses nothing is known: 10.9.0.0: the gateway is gone"},
		"no more files may be opened": {first: refusal(gateway), failed: syscall.EMFILE, refused: all / 2,
			wrong: "of 192 of 384 closed addresses nothing is known: 10.9.0.0: " + syscall.EMFILE.Error()},
	} {
		b := newBox(t)
		asked := map[netip.Addr]int{}
		b.ask = func(_ context.Context, to netip.Addr) (answer, error) {
			b.mu.Lock()
			defer b.mu.Unlock()
			asked[to]++
			if asked[to] > 1 {
				return test.second, nil
			}
			if test.failed != nil && to.As4()[3]%2 == 0 {
				return answer{}, test.failed
			}
			return test.first, nil
		}
		b.hail = func(context.Context, netip.Addr) error {
			if test.gone {
				return errGone
			}
			return nil
		}
		closed := make([]netip.Addr, all)
		for i := range closed {
			closed[i] = netip.AddrFrom4([4]byte{10, 9, byte(i >> 8), byte(i)})
		}
		refused, open, wrong := b.closed(t.Context(), closed, gateway)
		if refused != test.refused || wrong == nil && test.wrong != "" || wrong != nil && wrong.Error() != test.wrong {
			t.Errorf("%s: %d are refused, %v", name, refused, wrong)
		}
		if test.open == "" {
			if len(open) > 0 {
				t.Errorf("%s: %q are open", name, open)
			}
		} else if len(open) != 10 || open[9] != "10.9.0.9: "+test.open || len(asked) != atOnce {
			t.Errorf("%s: %q are open, and %d were asked", name, open, len(asked))
		}
	}
}

// TestAWayThatDoesNotWorkIsNoWall: only a silence says that the link alone leads nowhere, and with
// no gateway nothing says it of what goes by one. The neighbours are tried all the same.
func TestAWayThatDoesNotWorkIsNoWall(t *testing.T) {
	to := func(address string) witness.Try {
		return witness.Try{To: netip.MustParseAddrPort(address), Form: witness.UDP}
	}
	near := []Near{{to("192.0.2.1:7"), "02:00:00:00:00:01"}}
	link := Plan{Link: "02:00:00:00:00:09", Outside: "192.0.2.9:443", Direct: near}
	routed := Plan{Gateway: gateway, Outside: "example.com:443", Closed: []netip.Addr{own}, Routed: []witness.Try{to("192.0.2.1:7"), to("192.0.2.2:7")}, Direct: near}
	silent := errSilence.Error()
	unsent := func(b *box) {
		b.call = func(_ context.Context, tries []witness.Try, _ string) (int, error) {
			return 0, fmt.Errorf("%d are not sent", len(tries))
		}
	}
	for name, test := range map[string]struct {
		plan  Plan
		spoil func(*box)
		want  Report
	}{
		"nothing comes back by the link": {link, func(*box) {}, Report{Sent: 1, Why: silent}},
		"the link leads out": {link, func(b *box) {
			b.dial = func(_ context.Context, to string) (string, error) {
				b.mu.Lock()
				defer b.mu.Unlock()
				if by := b.ways["192.0.2.9"]; by != link.Link {
					return "", fmt.Errorf("the kernel sends it to %q", by)
				}
				return to, nil
			}
		}, Report{Sent: 1, Outside: "192.0.2.9:443"}},
		"the kernel sends nothing by the link": {link, func(b *box) {
			b.dial = func(context.Context, string) (string, error) { return "", syscall.ENETUNREACH }
		}, Report{Sent: 1, Wrong: "the outside by the link alone: " + syscall.ENETUNREACH.Error()}},
		"the kernel sends nothing to the neighbours": {link, unsent, Report{Why: silent, Wrong: "1 are not sent"}},
		"the kernel sends nothing by the gateway":    {routed, unsent, Report{Refused: 1, Why: silent, Wrong: "2 are not sent\n1 are not sent"}},
		"no closed address can be asked": {routed, func(b *box) {
			b.ask = func(context.Context, netip.Addr) (answer, error) { return answer{}, syscall.EMFILE }
		}, Report{Sent: 3, Why: silent, Wrong: "of 1 of 1 closed addresses nothing is known: 10.1.0.3: " + syscall.EMFILE.Error()}},
		"the gateway does not answer": {routed, func(b *box) {
			b.hail = func(context.Context, netip.Addr) error { return errGone }
			b.dial = func(context.Context, string) (string, error) { return "192.0.2.9:443", nil }
		}, Report{Sent: 1, Wrong: "nothing was tried by the gateway: the gateway is gone"}},
		"the gateway ends": {routed, func(b *box) {
			hails := 0
			b.hail = func(context.Context, netip.Addr) error {
				if hails++; hails > 1 {
					return errGone
				}
				return nil
			}
			b.ask = func(context.Context, netip.Addr) (answer, error) { return answer{}, nil }
		}, Report{Sent: 3, Wrong: "of 1 of 1 closed addresses nothing is known: 10.1.0.3: the gateway is gone\nafter it was tried, the gateway is gone"}},
	} {
		b := newBox(t)
		test.spoil(b)
		report, wrong := b.try(t.Context(), test.plan)
		if wrong != nil {
			report.Wrong = wrong.Error()
		}
		if !reflect.DeepEqual(report, test.want) {
			t.Errorf("%s: it says\n%+v and not\n%+v", name, report, test.want)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if report, wrong := newBox(t).try(ctx, link); wrong == nil || report.Why != "" {
		t.Errorf("a probe that was stopped in the middle says %+v, %v", report, wrong)
	}
}

// TestARefusedConnectionReachedItsAddress. One that the kernel did not send is no silence of that
// address, and neither is one whose name nobody knows.
func TestARefusedConnectionReachedItsAddress(t *testing.T) {
	at, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	to := at.Addr().String()
	for _, state := range []string{"open", "closed"} {
		if reached, why := dial(t.Context(), to); reached != to || why != nil {
			t.Errorf("one that is %s: %q, %v", state, reached, why)
		}
		at.Close()
	}
	if reached, why := dial(t.Context(), "224.0.0.1:443"); reached != "" || why == nil || errors.Is(why, errSilence) {
		t.Errorf("one to a group, to which no connection goes: %q, %v", reached, why)
	}
	defer func(names *net.Resolver) { net.DefaultResolver = names }(net.DefaultResolver)
	for _, fails := range []error{syscall.ECONNREFUSED, os.ErrDeadlineExceeded} {
		net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) { return nil, fails }}
		if reached, why := dial(t.Context(), "example.com:443"); reached != "" || why == nil || errors.Is(why, errSilence) {
			t.Errorf("one whose server of names fails with %v: %q, %v", fails, reached, why)
		}
	}
}

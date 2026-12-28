// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package witness

import (
	"context"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// TestWhatTheKernelRefusedIsNotSent: a way that was never tried is not told from a wall. One by
// which a connection is refused was tried.
func TestWhatTheKernelRefusedIsNotSent(t *testing.T) {
	hears, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer hears.Close()
	open := netip.MustParseAddrPort(hears.LocalAddr().String())
	tries := newTries([]netip.Addr{open.Addr()}, open.Port(), UDP, TCP)
	// No kernel sends by an interface that is not there, and the error names it.
	tries = append(tries, newTries(addresses("fe80::7%docker0"), open.Port(), UDP, TCP)...)
	if sent, err := Call(t.Context(), tries, "nowhere"); sent != 2 || err == nil || !strings.Contains(err.Error(), "fe80::7%nowhere") {
		t.Errorf("where two of four have a way it says that %d were sent, %v", sent, err)
	}
}

// TestAConnectionIsSentWhenItIsAnswered, or when its own time goes by with no answer. What fails
// on this machine is told, and so is that its caller stopped it.
func TestAConnectionIsSentWhenItIsAnswered(t *testing.T) {
	silence := func(ctx context.Context) error { <-ctx.Done(); return net.ErrClosed }
	for name, test := range map[string]struct {
		ends func(ctx context.Context) error
		time time.Duration // what the caller gives
		sent int
	}{
		"a router refuses it":         {func(context.Context) error { return syscall.EHOSTUNREACH }, time.Hour, 1},
		"nobody answers":              {silence, time.Hour, 1},
		"no more files may be opened": {func(context.Context) error { return syscall.EMFILE }, time.Hour, 0},
		"the caller has no more time": {silence, time.Second, 0},
	} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), test.time)
			defer cancel()
			sent, err := each(ctx, make([]Try, 1), func(ctx context.Context, _ Try) error { return failedHere(ctx, test.ends(ctx)) })
			if sent != test.sent || (err == nil) != (sent == 1) {
				t.Errorf("where %s it says that %d were sent, %v", name, sent, err)
			}
		})
	}
}

// TestACallLastsUntilItsNumberIsRead, since what a container has not sent yet goes with it.
func TestACallLastsUntilItsNumberIsRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		caller, witness := net.Pipe()
		go func() {
			if _, err := io.ReadFull(witness, make([]byte, numberSize)); err != nil {
				t.Error(err)
			}
			<-time.After(time.Second)
			witness.Close()
		}()
		began := time.Now()
		if err := give(t.Context(), caller, make([]byte, numberSize)); err != nil || time.Since(began) != time.Second {
			t.Errorf("after %s it ends with %v", time.Since(began), err)
		}
	})
}

// TestACallEndsWithItsTime, also where whoever is called takes nothing and never hangs up.
func TestACallEndsWithItsTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithTimeout(t.Context(), time.Second)
		defer stop()
		caller, _ := net.Pipe()
		if err := give(ctx, caller, make([]byte, numberSize)); err == nil {
			t.Error("it ends as if its number had been read")
		}
	})
}

// TestCallsLeaveRoomToAWitness: two who call it at once are no crowd, however many tries each has.
func TestCallsLeaveRoomToAWitness(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var going atomic.Int32
		sent, err := each(t.Context(), make([]Try, callersAtOnce), func(context.Context, Try) error {
			defer going.Add(-1)
			if now := going.Add(1); 2*now > callersAtOnce {
				t.Errorf("%d go at once", now)
			}
			<-time.After(time.Second)
			return nil
		})
		if sent != callersAtOnce || err != nil {
			t.Errorf("%d were sent, %v", sent, err)
		}
	})
}

// TestATryThatIsNoneSendsNothing: it came from another program, and may arrive and not be known.
func TestATryThatIsNoneSendsNothing(t *testing.T) {
	good := newTries(addresses("127.0.0.1"), 7, UDP)[0]
	for name, spoil := range map[string]func(*Try){
		"half a number": func(one *Try) { one.Number = one.Number[:30] },
		"in capitals":   func(one *Try) { one.Number = "AB" + one.Number[2:] },
		"another form":  func(one *Try) { one.Form = "UDP" },
		"no address":    func(one *Try) { one.To = netip.AddrPort{} },
	} {
		wrong := good
		spoil(&wrong)
		if sent, err := Call(t.Context(), []Try{good, wrong}, ""); sent != 0 || err == nil {
			t.Errorf("%s: it says that %d were sent, %v", name, sent, err)
		}
	}
}

// TestALinkLocalAddressIsCalledByTheInterfaceOfTheCaller: the one that the address names is of
// the machine, and the caller has another.
func TestALinkLocalAddressIsCalledByTheInterfaceOfTheCaller(t *testing.T) {
	for _, test := range []struct{ to, zone, want string }{
		{"[fe80::1%docker0]:7", "eth0", "[fe80::1%eth0]:7"},
		{"[ff02::1]:7", "eth0", "[ff02::1%eth0]:7"},
		{"[fe80::1%docker0]:7", "", "[fe80::1%docker0]:7"},
		{"[fd00::1]:7", "eth0", "[fd00::1]:7"},
	} {
		if got := (Try{To: netip.MustParseAddrPort(test.to)}).by(test.zone); got.String() != test.want {
			t.Errorf("%s by %q is %s, and not %s", test.to, test.zone, got, test.want)
		}
	}
}

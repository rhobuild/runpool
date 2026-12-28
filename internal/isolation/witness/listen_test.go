// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package witness

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func addresses(texts ...string) (all []netip.Addr) {
	for _, text := range texts {
		all = append(all, netip.MustParseAddr(text))
	}
	return all
}

// many gives addresses of a machine, more than a witness calls at once and half of each family.
func many() (all []netip.Addr) {
	one, other := netip.MustParseAddr("10.9.0.1"), netip.MustParseAddr("fd00:9::1")
	for range callersAtOnce {
		all = append(all, one, other)
		one, other = one.Next(), other.Next()
	}
	return all
}

// TestOnlyWhatArrivesIsHeard by the sockets of this machine, at loopback.
func TestOnlyWhatArrivesIsHeard(t *testing.T) {
	here := addresses("127.0.0.1")
	if probe, err := net.Listen("tcp6", "[::1]:0"); err == nil { // This machine has IPv6.
		probe.Close()
		here = append(here, netip.IPv6Loopback())
	}
	w, err := machine{own: func(context.Context) ([]netip.Addr, error) { return here, nil }, open: open, call: Call}.listen(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(w.At(), here) {
		t.Errorf("it hears itself at %v, and not at %v", w.At(), here)
	}
	want := map[string]bool{}
	for _, try := range w.Expect(here) {
		want[try.Number] = false // Nobody sends it.
	}
	tries := w.Expect(here)
	for _, try := range tries {
		want[try.Number] = true
	}
	tries = append(tries, newTries(here, w.Port(), TCP, UDP)...) // Nobody awaits these.
	if sent, err := Call(t.Context(), tries, ""); sent != len(tries) || err != nil {
		t.Errorf("%d numbers of %d were sent, %v", sent, len(tries), err)
	}
	if heard, err := w.Close(t.Context()); err != nil || !maps.Equal(heard, want) {
		t.Errorf("it hears %v, %v, and not %v", heard, err, want)
	}
}

func TestEachAddressIsTriedByBothForms(t *testing.T) {
	inTown(t, func(t *testing.T, _ *town, w *Witness) {
		var got []string
		for _, try := range w.Expect(addresses("10.1.0.1", "fe80::1%docker0", "::ffff:10.1.0.2", "ff02::1")) {
			got = append(got, fmt.Sprint(try.Form, " ", try.To))
		}
		want := []string{
			"tcp 10.1.0.1:7", "udp 10.1.0.1:7", "tcp [fe80::1%docker0]:7", "udp [fe80::1%docker0]:7",
			"tcp 10.1.0.2:7", "udp 10.1.0.2:7", // It is of IPv4, however it is written.
			"udp [ff02::1]:7", // No connection goes to a group.
		}
		if !slices.Equal(got, want) {
			t.Errorf("the tries are %v, and not %v", got, want)
		}
		if _, err := w.Close(t.Context()); err != nil {
			t.Error(err)
		}
	})
}

// TestAddressesThatLeftStopNothing, however many stand before those that hear.
func TestAddressesThatLeftStopNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		left := many()
		here := &town{own: append(left, four, six), lost: func(try Try) bool { return slices.Contains(left, try.To.Addr()) }}
		began := time.Now()
		w, err := here.listen(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(w.At(), []netip.Addr{four, six}) || time.Since(began) > 4*time.Second {
			t.Errorf("after %s it hears itself at %v", time.Since(began), w.At())
		}
		if _, err := w.Close(t.Context()); err != nil {
			t.Error(err)
		}
	})
}

// TestAnAddressThatIsNewIsHeard: one of IPv6 hears once the kernel found that nobody else has it,
// which takes up to two seconds and what a busy machine adds. Left out, no job would be tried against it.
func TestAnAddressThatIsNewIsHeard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		came := time.Now()
		here := &town{own: append(addresses("fd00::1"), four, six), lost: func(try Try) bool {
			return try.To.Addr() == six && time.Since(came) < 2500*time.Millisecond
		}}
		w, err := here.listen(t.Context())
		if err != nil || !slices.Equal(w.At(), here.own) {
			t.Fatalf("it gives %+v, %v", w, err)
		}
		if _, err := w.Close(t.Context()); err != nil {
			t.Error(err)
		}
	})
}

// TestAFamilyInWhichNothingIsHeardIsAnError, as where the firewall of the machine drops what it
// sends to itself: the silence of a job would prove nothing there.
func TestAFamilyInWhichNothingIsHeardIsAnError(t *testing.T) {
	for _, form := range []Form{TCP, UDP} {
		synctest.Test(t, func(t *testing.T) {
			here := &town{own: []netip.Addr{four, six}, lost: func(try Try) bool { return try.To.Addr() == six && try.Form == form }}
			w, err := here.listen(t.Context())
			if err == nil || w != nil || !strings.Contains(err.Error(), "over IPv6") {
				t.Errorf("with none by %s it gives %v, %v", form, w, err)
			}
		})
	}
}

// TestWhyAWitnessIsDeafIsTold: a call that does not leave looks like a machine that does not hear.
func TestWhyAWitnessIsDeafIsTold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fails := errors.New("too many open files")
		here := &town{}
		m := machine{open: here.open, own: func(context.Context) ([]netip.Addr, error) { return []netip.Addr{four}, nil }}
		m.call = func(context.Context, []Try, string) (int, error) { return 0, fails }
		if w, err := m.listen(t.Context()); w != nil || !errors.Is(err, fails) {
			t.Errorf("it gives %v, %v", w, err)
		}
	})
}

// TestAPortThatAnotherHasIsLeft: one that is free for the first socket may be taken for the next.
func TestAPortThatAnotherHasIsLeft(t *testing.T) {
	other, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	theirs := netip.MustParseAddrPort(other.LocalAddr().String()).Port()
	s, err := open(t.Context(), theirs)
	if err != nil || s.port == theirs {
		t.Errorf("where another has the port %d it opens %d, %v", theirs, s.port, err)
	}
	s.close()
}

// TestAWitnessOfNoAddressIsAnError: nothing would be sent to it, and nothing arrive.
func TestAWitnessOfNoAddressIsAnError(t *testing.T) {
	loopback := func(context.Context) ([]netip.Addr, error) { return addresses("127.0.0.1", "::1"), nil }
	if w, err := Listen(t.Context(), loopback); err == nil || w != nil {
		t.Errorf("with loopback alone it gives %v, %v", w, err)
	}
}

// TestAnAddressThatDoesNotNameItsLinkIsAnError: nobody can call it from here, so it would be
// taken for one that left.
func TestAnAddressThatDoesNotNameItsLinkIsAnError(t *testing.T) {
	if got, err := outside(addresses("10.0.0.7", "fe80::7")); err == nil {
		t.Errorf("it gives %v", got)
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package witness

import (
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/hostnet"
)

// TestThisMachineHearsItself by the way of the controller: its own addresses, its own sockets and
// its own calls. An address that leaves meanwhile proves nothing.
func TestThisMachineHearsItself(t *testing.T) {
	w, err := Listen(t.Context(), hostnet.Addresses)
	if err != nil {
		t.Fatal(err)
	}
	tries := w.Expect(w.At())
	_, failed := Call(t.Context(), tries, "")
	heard, err := w.Close(t.Context())
	if err != nil {
		t.Error(err)
	}
	own, err := hostnet.Addresses(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, try := range tries {
		if !heard[try.Number] && slices.Contains(own, try.To.Addr()) {
			t.Errorf("the number to %s by %s did not arrive, %v", try.To, try.Form, failed)
		}
	}
}

// TestADatagramThatTheKernelLostIsNoSilence: it may have had the number of a job. The kernel
// says so beside the first one for which it had room again.
func TestADatagramThatTheKernelLostIsNoSilence(t *testing.T) {
	s, err := open(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.datagrams[0].(*net.UDPConn).SetReadBuffer(1); err != nil { // The kernel gives the least that it can.
		t.Fatal(err)
	}
	here := addresses("127.0.0.1")
	send := func(tries []Try) {
		t.Helper()
		if _, err := Call(t.Context(), tries, ""); err != nil {
			t.Fatal(err)
		}
	}
	send(newTries(slices.Repeat(here, 1000), s.port, UDP)) // Nobody reads them, and most find no room.
	last, n := newTries(here, s.port, UDP), &numbers{awaited: map[string]awaited{}}
	n.await(last)
	e := hear(s, n)
	for arrived := false; !arrived; { // The kernel makes room in its own time.
		send(last)
		select {
		case <-n.arrival(last[0].Number):
			arrived = true
		case <-time.After(time.Millisecond):
		}
	}
	if err := e.end(); err == nil || !strings.Contains(err.Error(), "no room for") {
		t.Errorf("it ends with %v", err)
	}
}

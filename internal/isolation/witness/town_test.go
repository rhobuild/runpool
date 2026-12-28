// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package witness

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"
)

var (
	four = netip.MustParseAddr("10.0.0.7")
	six  = netip.MustParseAddr("fd00::7")
)

// town stands for the machine and its networks, so that time counts in a bubble. What is called
// arrives at the sockets of its family, whatever the address, unless it is lost.
type town struct {
	own  []netip.Addr
	lost func(Try) bool

	tcp map[string]stream // by family, those of the port that is open
	udp map[string]packets
}

// inTown runs a test in a bubble, with a witness of a machine that hears itself at one address
// of each family. The bubble refuses a witness that leaves a socket open.
func inTown(t *testing.T, test func(t *testing.T, here *town, w *Witness)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		here := &town{own: []netip.Addr{four, six}}
		w, err := here.listen(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		test(t, here, w)
	})
}

func (h *town) listen(ctx context.Context) (*Witness, error) {
	return machine{own: func(context.Context) ([]netip.Addr, error) { return h.own, nil }, open: h.open, call: h.call}.listen(ctx)
}

func (h *town) open(context.Context, uint16) (sockets, error) {
	h.tcp, h.udp = map[string]stream{}, map[string]packets{}
	s := sockets{port: 7}
	for _, family := range []string{"IPv4", "IPv6"} {
		h.tcp[family], h.udp[family] = stream{newSocket[net.Conn]()}, packets{newSocket[[]byte]()}
		s.streams, s.datagrams = append(s.streams, h.tcp[family]), append(s.datagrams, h.udp[family])
	}
	return s, nil
}

func (h *town) call(ctx context.Context, tries []Try, _ string) (sent int, err error) {
	return each(ctx, tries, h.send)
}

func (h *town) send(ctx context.Context, try Try) error {
	number, err := try.bytes()
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err() // as a dialer does
	}
	lost := h.lost != nil && h.lost(try)
	switch {
	case try.Form == UDP && lost:
		return nil // Who sent it does not see that it is.
	case try.Form == UDP:
		h.udp[family(try.To.Addr())].come <- number
		return nil
	case lost:
		<-ctx.Done()
		return failedHere(ctx, ctx.Err())
	}
	return failedHere(ctx, give(ctx, h.comes(try.To.Addr()), number))
}

// comes is a caller who says nothing yet.
func (h *town) comes(to netip.Addr) net.Conn {
	caller, inside := net.Pipe()
	h.tcp[family(to)].come <- line{inside}
	return caller
}

// line is a pipe that takes a limit of time as a socket does, also when the other end has left.
type line struct{ net.Conn }

func (l line) SetReadDeadline(at time.Time) error {
	if err := l.Conn.SetReadDeadline(at); !errors.Is(err, io.ErrClosedPipe) {
		return err
	}
	return nil
}

// socket gives what comes to it until it fails or is closed.
type socket[T any] struct {
	come   chan T
	fails  chan error
	closed chan struct{}
}

func newSocket[T any]() socket[T] {
	return socket[T]{make(chan T, 1000), make(chan error, 1), make(chan struct{})}
}

func (s socket[T]) next() (one T, err error) {
	select {
	case one = <-s.come:
		return one, nil
	case err = <-s.fails:
		return one, err
	case <-s.closed:
		return one, net.ErrClosed
	}
}

func (s socket[T]) Close() error {
	close(s.closed)
	return nil
}

type stream struct{ socket[net.Conn] }

func (s stream) Accept() (net.Conn, error) { return s.next() }
func (s stream) Addr() net.Addr            { return nil }

type packets struct{ socket[[]byte] }

func (p packets) ReadMsgUDPAddrPort(text, _ []byte) (size, sizeBeside, flags int, from netip.AddrPort, err error) {
	one, err := p.next()
	return copy(text, one), 0, 0, from, err
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package witness

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"syscall"
)

// sockets are what a witness hears by, on one port and at every address: each form over each
// family has its own.
type sockets struct {
	port      uint16
	streams   []net.Listener
	datagrams []datagrams
}

// datagrams is what is asked of a net.UDPConn.
type datagrams interface {
	// ReadMsgUDPAddrPort also gives what the kernel says beside a datagram.
	ReadMsgUDPAddrPort(text, beside []byte) (size, sizeBeside, flags int, from netip.AddrPort, err error)
	Close() error
}

func (s sockets) close() {
	for _, one := range s.streams {
		one.Close()
	}
	for _, one := range s.datagrams {
		one.Close()
	}
}

// open takes a port that is free for each of them. It begins with the one that is asked for,
// and 0 is any.
func open(ctx context.Context, port uint16) (sockets, error) {
	var taken error
	for range 10 {
		s, err := on(ctx, port)
		if err == nil {
			return s, nil
		}
		s.close()
		if !errors.Is(err, syscall.EADDRINUSE) {
			return sockets{}, err
		}
		taken, port = err, 0
	}
	return sockets{}, fmt.Errorf("no port is free for both forms: %w", taken)
}

// on opens them on one port, and gives those that it opened also when one fails. Each family
// has its own because a socket for both may get a port that another program has over IPv4, as
// on macOS, and then that one gets what comes there.
func on(ctx context.Context, port uint16) (sockets, error) {
	s := sockets{port: port}
	for _, family := range []string{"4", "6"} {
		stream, err := new(net.ListenConfig).Listen(ctx, "tcp"+family, fmt.Sprintf(":%d", s.port))
		if errors.Is(err, syscall.EAFNOSUPPORT) {
			continue // The kernel does not have this family, so nobody can call over it.
		}
		if err != nil {
			return s, err
		}
		s.streams = append(s.streams, stream)
		at, err := netip.ParseAddrPort(stream.Addr().String())
		if err != nil {
			return s, err
		}
		s.port = at.Port()
		packets, err := (&net.ListenConfig{Control: countLost}).ListenPacket(ctx, "udp"+family, fmt.Sprintf(":%d", s.port))
		if err != nil {
			return s, err
		}
		s.datagrams = append(s.datagrams, packets.(*net.UDPConn))
	}
	return s, nil
}

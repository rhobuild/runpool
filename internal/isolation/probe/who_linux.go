// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package probe

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"syscall"
)

// keepWho has the kernel keep the word of who refuses what goes by a socket.
func keepWho(form, _ string, socket syscall.RawConn) error {
	level, option := syscall.IPPROTO_IP, syscall.IP_RECVERR
	if form == "udp6" {
		level, option = syscall.IPPROTO_IPV6, syscall.IPV6_RECVERR
	}
	var refused error
	err := socket.Control(func(number uintptr) {
		refused = os.NewSyscallError("setsockopt", syscall.SetsockoptInt(int(number), level, option, 1))
	})
	return errors.Join(err, refused)
}

// who gives the word that the kernel kept.
func who(line net.Conn) (answer, error) {
	socket, err := line.(*net.UDPConn).SyscallConn()
	if err != nil {
		return answer{}, err
	}
	beside := make([]byte, 256)
	var size int
	var none error
	err = socket.Control(func(number uintptr) {
		_, size, _, _, none = syscall.Recvmsg(int(number), make([]byte, 1), beside, syscall.MSG_ERRQUEUE)
	})
	if err = errors.Join(err, os.NewSyscallError("recvmsg", none)); err != nil {
		return answer{}, fmt.Errorf("the kernel kept no word of who refused: %w", err)
	}
	all, err := syscall.ParseSocketControlMessage(beside[:size])
	if err != nil {
		return answer{}, fmt.Errorf("the word of who refused: %w", err)
	}
	for _, one := range all {
		four := one.Header.Level == syscall.IPPROTO_IP && one.Header.Type == syscall.IP_RECVERR
		six := one.Header.Level == syscall.IPPROTO_IPV6 && one.Header.Type == syscall.IPV6_RECVERR
		if four || six {
			return refusedBy(one.Data)
		}
	}
	return answer{}, errors.New("the kernel does not say who refused")
}

// refusedBy reads a sock_extended_err of linux/errqueue.h, and behind it the address of who sent
// the word, as a sockaddr. One of no family is the kernel's own word, of what it did not send.
func refusedBy(word []byte) (a answer, err error) {
	const (
		ofICMP, ofICMPv6 = 2, 3 // whence the word came
		address          = 16   // where the sockaddr begins
	)
	order := binary.NativeEndian
	if len(word) < address+syscall.SizeofSockaddrInet4 {
		return a, fmt.Errorf("the word of who refused has %d bytes", len(word))
	}
	origin, family, from := word[4], order.Uint16(word[address:]), word[address:]
	a.kind, a.code = word[5], word[6]
	switch {
	case origin == ofICMP && family == syscall.AF_INET:
		a.by = netip.AddrFrom4([4]byte(from[4:8]))
	case origin == ofICMPv6 && family == syscall.AF_INET6 && len(from) >= syscall.SizeofSockaddrInet6:
		a.by = netip.AddrFrom16([16]byte(from[8:24]))
	default:
		return answer{}, fmt.Errorf("the kernel refused it itself: %w", syscall.Errno(order.Uint32(word)))
	}
	return a, nil
}

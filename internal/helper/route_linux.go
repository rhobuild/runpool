// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"syscall"
)

// route makes the gateway the default route, by one message to the kernel.
func route(gateway netip.Addr) error {
	socket, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err != nil {
		return fmt.Errorf("a socket to the kernel: %w", err)
	}
	defer func() { _ = syscall.Close(socket) }() // The answer was read or was not.
	kernel := &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}
	if err := syscall.Sendto(socket, defaultRoute(gateway), 0, kernel); err != nil {
		return fmt.Errorf("ask for the default route: %w", err)
	}
	answer := make([]byte, syscall.Getpagesize())
	size, _, err := syscall.Recvfrom(socket, answer, 0)
	if err != nil {
		return fmt.Errorf("the kernel's answer: %w", err)
	}
	if err := acknowledged(answer[:size]); err != nil {
		return fmt.Errorf("the default route by %s: %w", gateway, err)
	}
	return nil
}

// defaultRoute is the message: a header, a route with no destination, and the
// address of the gateway as its one attribute.
func defaultRoute(gateway netip.Addr) []byte {
	const size = syscall.SizeofNlMsghdr + syscall.SizeofRtMsg + syscall.SizeofRtAttr + 4
	order := binary.NativeEndian
	message := make([]byte, 0, size)
	message = order.AppendUint32(message, size)
	message = order.AppendUint16(message, syscall.RTM_NEWROUTE)
	message = order.AppendUint16(message, syscall.NLM_F_REQUEST|syscall.NLM_F_ACK|syscall.NLM_F_CREATE|syscall.NLM_F_EXCL)
	message = order.AppendUint32(message, 1) // The number of the message.
	message = order.AppendUint32(message, 0) // The kernel fills in who asks.
	message = append(message,
		syscall.AF_INET, 0, 0, 0, // The family, and no destination, source or service.
		syscall.RT_TABLE_MAIN, syscall.RTPROT_STATIC, syscall.RT_SCOPE_UNIVERSE, syscall.RTN_UNICAST)
	message = order.AppendUint32(message, 0) // No flag.
	message = order.AppendUint16(message, syscall.SizeofRtAttr+4)
	message = order.AppendUint16(message, syscall.RTA_GATEWAY)
	address := gateway.As4()
	return append(message, address[:]...)
}

// acknowledged reads the kernel's answer: an error whose number is 0 is a
// yes.
func acknowledged(answer []byte) error {
	messages, err := syscall.ParseNetlinkMessage(answer)
	if err != nil {
		return err
	}
	for _, message := range messages {
		if message.Header.Type != syscall.NLMSG_ERROR || len(message.Data) < 4 {
			continue
		}
		if number := int32(binary.NativeEndian.Uint32(message.Data)); number != 0 {
			return syscall.Errno(-number)
		}
		return nil
	}
	return fmt.Errorf("%d messages, and none is an answer", len(messages))
}

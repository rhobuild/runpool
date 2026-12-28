// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package netroute

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"syscall"
)

func byDefault(gateway netip.Addr) error { return ask(defaultRoute(gateway)) }

func defaultRoute(gateway netip.Addr) []byte {
	return message(syscall.RTM_NEWROUTE, syscall.NLM_F_EXCL, route(gateway, 0, syscall.RT_SCOPE_UNIVERSE),
		value{syscall.RTA_GATEWAY, gateway.AsSlice()})
}

func neighbour(address netip.Addr, link string, hardware net.HardwareAddr) error {
	if len(hardware) != sizeOfHardware { // The kernel takes a longer one, and leaves out its end.
		return errors.New("it is no hardware address of Ethernet")
	}
	out, err := net.InterfaceByName(link)
	if err != nil {
		return err
	}
	order := binary.NativeEndian
	number := order.AppendUint32(nil, uint32(out.Index))
	entry := append([]byte{family(address), 0, 0, 0}, number...)
	entry = append(order.AppendUint16(entry, neverAsked), 0, 0) // No flag, and the kernel knows its kind.
	err = ask(message(syscall.RTM_NEWNEIGH, syscall.NLM_F_REPLACE, entry,
		value{neighbourAddress, address.AsSlice()}, value{neighbourHardware, hardware}))
	if err != nil || address.Is6() && address.IsLinkLocalUnicast() { // The link has a route to those.
		return err
	}
	return ask(message(syscall.RTM_NEWROUTE, syscall.NLM_F_REPLACE, route(address, address.BitLen(), syscall.RT_SCOPE_LINK),
		value{syscall.RTA_DST, address.AsSlice()}, value{syscall.RTA_OIF, number}))
}

// What linux/neighbour.h names and syscall has not.
const (
	neighbourAddress  = 1
	neighbourHardware = 2
	neverAsked        = 0x80 // the state of a neighbour that somebody wrote, and that never changes

	sizeOfHardware = 6
)

// route is the fixed part of one, to the first bits of an address of this family.
func route(of netip.Addr, bits int, scope byte) []byte {
	return []byte{
		family(of), byte(bits), 0, 0, // No source and no service.
		syscall.RT_TABLE_MAIN, syscall.RTPROT_STATIC, scope, syscall.RTN_UNICAST,
		0, 0, 0, 0, // No flag.
	}
}

func family(of netip.Addr) byte {
	if of.Is4() {
		return syscall.AF_INET
	}
	return syscall.AF_INET6
}

type value struct {
	kind uint16
	text []byte
}

// message asks for an entry to be made: a header, the fixed part of the entry, and its values.
func message(kind, flags uint16, entry []byte, values ...value) []byte {
	order := binary.NativeEndian
	out := append(make([]byte, syscall.NLMSG_HDRLEN), entry...)
	for _, one := range values {
		out = order.AppendUint16(out, uint16(syscall.SizeofRtAttr+len(one.text)))
		out = order.AppendUint16(out, one.kind)
		out = append(out, one.text...)
		out = append(out, make([]byte, -len(out)&3)...) // Each begins at a multiple of four.
	}
	order.PutUint32(out, uint32(len(out)))
	order.PutUint16(out[4:], kind)
	order.PutUint16(out[6:], syscall.NLM_F_REQUEST|syscall.NLM_F_ACK|syscall.NLM_F_CREATE|flags)
	order.PutUint32(out[8:], 1) // The number of the message. The kernel fills in who asks.
	return out
}

// ask gives the kernel a message, and waits for its answer.
func ask(message []byte) error {
	socket, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err != nil {
		return fmt.Errorf("a socket to the kernel: %w", err)
	}
	defer func() { _ = syscall.Close(socket) }() // The answer was read or was not.
	if err := syscall.Sendto(socket, message, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		return fmt.Errorf("ask the kernel: %w", err)
	}
	answer := make([]byte, syscall.Getpagesize())
	size, _, err := syscall.Recvfrom(socket, answer, 0)
	if err != nil {
		return fmt.Errorf("the kernel's answer: %w", err)
	}
	return acknowledged(answer[:size])
}

// acknowledged reads the kernel's answer: an error whose number is 0 is a yes.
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

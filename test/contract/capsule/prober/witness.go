// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build linux

package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/rhobuild/runpool/v2/test/contract/capsule/prober/wire"
)

// witnessed is where the witness of a container tells what has arrived.
const witnessed = "@prober"

// everything is the number of the kernel for the packets of every protocol, as the
// network writes it.
const everything = 0x0300

// witness hears each packet that arrives at the container, whatever listens for it, and
// answers at some ports. That a client heard nothing says little: this one says what came.
func witness(ctx context.Context, ports []string) error {
	ended := make(chan error)
	go func() { ended <- hears(ctx) }()
	for _, port := range ports {
		stream, err := new(net.ListenConfig).Listen(ctx, "tcp4", ":"+port)
		if err != nil {
			return err
		}
		datagrams, err := new(net.ListenConfig).ListenPacket(ctx, "udp4", ":"+port)
		if err != nil {
			return err
		}
		go func() { ended <- serveStreams(stream) }()
		go func() { ended <- serveDatagrams(ctx, datagrams) }()
	}
	return <-ended
}

func hears(ctx context.Context) error {
	from, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_DGRAM, everything)
	if err != nil {
		return err
	}
	teller, err := new(net.ListenConfig).Listen(ctx, "unix", witnessed)
	if err != nil {
		return err
	}
	var mu sync.Mutex
	arrived := map[wire.Packet]struct{}{}
	go func() {
		for {
			to, err := teller.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			told := slices.Collect(maps.Keys(arrived))
			clear(arrived)
			mu.Unlock()
			_ = errors.Join(json.NewEncoder(to).Encode(told), to.Close()) //nolint:errcheck // whoever asked sees it
		}
	}()
	bytes := make([]byte, 1<<16)
	for {
		n, sender, err := syscall.Recvfrom(from, bytes, 0)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		link, ok := sender.(*syscall.SockaddrLinklayer)
		if !ok || link.Pkttype == syscall.PACKET_OUTGOING || link.Hatype == syscall.ARPHRD_LOOPBACK {
			continue
		}
		if one, ok := parsed(bytes[:n]); ok {
			mu.Lock()
			arrived[one] = struct{}{}
			mu.Unlock()
		}
	}
}

// parsed reads the header of a packet of IP, of either version.
func parsed(b []byte) (one wire.Packet, ok bool) {
	var rest []byte
	switch {
	case len(b) >= 20 && b[0]>>4 == 4:
		one.Proto, one.From, one.To = b[9], netip.AddrFrom4([4]byte(b[12:16])), netip.AddrFrom4([4]byte(b[16:20]))
		rest = b[min(len(b), int(b[0]&15)*4):]
	case len(b) >= 40 && b[0]>>4 == 6:
		one.Proto, one.From, one.To = b[6], netip.AddrFrom16([16]byte(b[8:24])), netip.AddrFrom16([16]byte(b[24:40]))
		rest = b[40:]
	default:
		return one, false
	}
	if (one.Proto == syscall.IPPROTO_TCP || one.Proto == syscall.IPPROTO_UDP) && len(rest) >= 4 {
		one.Port = binary.BigEndian.Uint16(rest[2:4])
	}
	return one, true
}

func serveStreams(from net.Listener) error {
	for {
		one, err := from.Accept()
		if err != nil {
			return err
		}
		go func() { _ = errors.Join(converse(one), one.Close()) }() //nolint:errcheck // the client says what it saw
	}
}

// converse gives or takes bytes when it is told to, and gives back every other line.
func converse(with net.Conn) error {
	lines := bufio.NewReader(with)
	for {
		line, err := lines.ReadString('\n')
		if err != nil {
			return err
		}
		verb, many, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch verb {
		case "give", "take":
			bytes, err := count(many)
			if err != nil {
				return err
			}
			if verb == "give" {
				_, err = io.Copy(with, wire.Bytes(bytes))
				return err
			}
			sum := sha256.New()
			if _, err := io.CopyN(sum, lines, bytes); err != nil {
				return err
			}
			_, err = fmt.Fprintf(with, "%x", sum.Sum(nil))
			return err
		}
		if _, err := io.WriteString(with, line); err != nil {
			return err
		}
	}
}

// serveDatagrams gives each word back from the address that it was sent to, which is any.
func serveDatagrams(ctx context.Context, on net.PacketConn) error {
	from, ok := on.(*net.UDPConn)
	if !ok {
		return fmt.Errorf("a port of UDP is %T", on)
	}
	raw, err := from.SyscallConn()
	if err != nil {
		return err
	}
	var refused error
	if err := raw.Control(func(fd uintptr) {
		refused = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_PKTINFO, 1)
	}); err != nil || refused != nil {
		return errors.Join(err, refused)
	}
	word, beside := make([]byte, 1<<16), make([]byte, 256)
	for {
		n, m, _, sender, err := from.ReadMsgUDPAddrPort(word, beside)
		if err != nil {
			return err
		}
		messages, err := syscall.ParseSocketControlMessage(beside[:m])
		if err != nil || len(messages) != 1 || len(messages[0].Data) < syscall.SizeofInet4Pktinfo {
			return fmt.Errorf("the kernel does not say where a word was sent: %v, %w", messages, err)
		}
		// The interface, the address to answer from, and the one that the word was sent to.
		info := messages[0].Data
		to := netip.AddrFrom4([4]byte(info[8:12]))
		if code, ok := strings.CutPrefix(strings.TrimSpace(string(word[:n])), "icmp "); ok {
			if err := answerByICMP(ctx, code, sender, netip.AddrPortFrom(to, portOf(on))); err != nil {
				return err
			}
			continue
		}
		clear(info[:4])
		copy(info[4:8], info[8:12])
		// The kernel answers from no address that is everybody's, and the word came all the same.
		_, _, _ = from.WriteMsgUDPAddrPort(word[:n], beside[:m], sender) //nolint:errcheck // the client says what it saw
	}
}

func portOf(on net.PacketConn) uint16 {
	address, err := netip.ParseAddrPort(on.LocalAddr().String())
	if err != nil {
		return 0
	}
	return address.Port()
}

// answerByICMP says of a word from an address that it did not arrive, by a code of
// "destination unreachable". It comes from the own address of this container, as one of
// the machine comes from the next hop and never from where the word was going.
func answerByICMP(ctx context.Context, code string, sender, to netip.AddrPort) error {
	number, err := strconv.ParseUint(code, 10, 8)
	if err != nil {
		return err
	}
	const unreachable, header = 3, 8
	text := make([]byte, header, header+28)
	text[0], text[1] = unreachable, byte(number)
	binary.BigEndian.PutUint16(text[6:], wire.Shorter)
	// What did not arrive: its header of IP and that of UDP.
	source, target := sender.Addr().Unmap().As4(), to.Addr().As4()
	text = append(text, 0x45, 0, 0, 40, 0, 0, 0, 0, 64, syscall.IPPROTO_UDP, 0, 0)
	text = append(append(text, source[:]...), target[:]...)
	text = binary.BigEndian.AppendUint16(text, sender.Port())
	text = binary.BigEndian.AppendUint16(text, to.Port())
	text = append(text, 0, 20, 0, 0)
	binary.BigEndian.PutUint16(text[2:], checksum(text))
	out, err := new(net.ListenConfig).ListenPacket(ctx, "ip4:icmp", "0.0.0.0")
	if err != nil {
		return err
	}
	_, err = out.WriteTo(text, &net.IPAddr{IP: source[:]})
	return errors.Join(err, out.Close())
}

// checksum is the one of the internet, over an even number of bytes.
func checksum(text []byte) uint16 {
	var sum uint32
	for i := 0; i < len(text); i += 2 {
		sum += uint32(binary.BigEndian.Uint16(text[i:]))
	}
	for sum>>16 != 0 {
		sum = sum&0xffff + sum>>16
	}
	return ^uint16(sum)
}

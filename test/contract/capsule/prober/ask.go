// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build linux

package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rhobuild/runpool/v2/test/contract/capsule/prober/wire"
)

// patience is how long an answer may take. Nothing here leaves the machine.
const patience = 2 * time.Second

// atOnce is how many attempts go at the same time.
const atOnce = 128

// try sends each attempt of its input and tells, in their order, what came of them.
func try(ctx context.Context, in io.Reader, out io.Writer) error {
	var attempts []wire.Attempt
	if err := json.NewDecoder(in).Decode(&attempts); err != nil {
		return err
	}
	came, room := make([]string, len(attempts)), make(chan struct{}, atOnce)
	var all sync.WaitGroup
	for i, one := range attempts {
		room <- struct{}{}
		all.Go(func() {
			came[i] = attempt(ctx, one)
			<-room
		})
	}
	all.Wait()
	return json.NewEncoder(out).Encode(came)
}

func attempt(ctx context.Context, a wire.Attempt) string {
	to, err := dial(ctx, a)
	if err != nil {
		return told(err)
	}
	defer func() { _ = to.Close() }() // What came is known.
	word := strings.Repeat("a", max(a.Length, 1)) + "\n"
	if strings.HasPrefix(a.Proto, "ip4:") {
		word = portless
	}
	return told(answers(to, word))
}

// portless is the word of a protocol with no port. The kernel of a gateway answers a refusal
// only when the sum of 16 bits over such a packet is right, and that of the sender hears the
// answer only when it brings back eight bytes.
const portless = "\xff\xff\x00\x00\x00\x00\x00\x00"

func dial(ctx context.Context, a wire.Attempt) (net.Conn, error) {
	d := net.Dialer{Timeout: patience}
	if a.From.IsValid() {
		d.LocalAddr = net.UDPAddrFromAddrPort(netip.AddrPortFrom(a.From, 0))
		if a.Proto == "tcp" {
			d.LocalAddr = net.TCPAddrFromAddrPort(netip.AddrPortFrom(a.From, 0))
		}
	}
	if a.By.IsValid() {
		d.ControlContext = func(_ context.Context, _, _ string, c syscall.RawConn) (err error) {
			// Loose source and record route, of one stop: the kernel puts the end after it.
			way := append([]byte{131, 7, 4}, a.By.AsSlice()...)
			refused := c.Control(func(fd uintptr) {
				err = syscall.SetsockoptString(int(fd), syscall.IPPROTO_IP, syscall.IP_OPTIONS, string(append(way, 0)))
			})
			return errors.Join(refused, err)
		}
	}
	if strings.HasPrefix(a.Proto, "ip4:") {
		return d.DialContext(ctx, a.Proto, a.To.Addr().String())
	}
	return d.DialContext(ctx, a.Proto, a.To.String())
}

// answers sends one word and waits until it comes back.
func answers(to net.Conn, word string) error {
	if err := to.SetDeadline(time.Now().Add(patience)); err != nil {
		return err
	}
	if _, err := io.WriteString(to, word); err != nil {
		return err
	}
	back := make([]byte, len(word))
	if _, err := io.ReadFull(to, back); err != nil {
		return err
	}
	if string(back) != word {
		return fmt.Errorf("the answer is %q", back)
	}
	return nil
}

func told(err error) string {
	switch {
	case err == nil:
		return wire.Answered
	case errors.Is(err, syscall.EHOSTUNREACH):
		return wire.Refused
	case errors.Is(err, os.ErrDeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
		return wire.Silence
	}
	return err.Error()
}

// hold opens connections by turns to each address. At each line of its input it asks every
// one of them for an answer, tries one more, and tells.
func hold(ctx context.Context, many string, to []string, in io.Reader, out io.Writer) error {
	wanted, err := strconv.Atoi(many)
	if err != nil {
		return err
	}
	var addresses []netip.AddrPort
	for _, one := range to {
		address, err := netip.ParseAddrPort(one)
		if err != nil {
			return err
		}
		addresses = append(addresses, address)
	}
	type link struct {
		net.Conn
		to netip.AddrPort
	}
	var mu sync.Mutex
	var open []link
	each := func(count int, do func(i int)) {
		var all sync.WaitGroup
		room := make(chan struct{}, atOnce)
		for i := range count {
			room <- struct{}{}
			all.Go(func() {
				do(i)
				<-room
			})
		}
		all.Wait()
	}
	each(wanted, func(i int) {
		address := addresses[i%len(addresses)]
		if made, err := dial(ctx, wire.Attempt{Proto: "tcp", To: address}); err == nil {
			mu.Lock()
			defer mu.Unlock()
			open = append(open, link{made, address})
		}
	})
	tell, lines := json.NewEncoder(out), bufio.NewScanner(in)
	for lines.Scan() {
		held := wire.Held{Open: map[netip.AddrPort]int{}, Next: attempt(ctx, wire.Attempt{Proto: "tcp", To: addresses[0]})}
		each(len(open), func(i int) {
			if answers(open[i], "a\n") == nil {
				mu.Lock()
				defer mu.Unlock()
				held.Open[open[i].to]++
			}
		})
		if err := tell.Encode(held); err != nil {
			return err
		}
	}
	return lines.Err()
}

// fetch asks a server to give or to take so many bytes, and says the SHA-256 of them.
func fetch(ctx context.Context, address, verb, many string, out io.Writer) error {
	bytes, err := count(many)
	if err != nil {
		return err
	}
	to, err := new(net.Dialer).DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	defer func() { _ = to.Close() }() // What came is known.
	if err := to.SetDeadline(time.Now().Add(time.Minute)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(to, "%s %d\n", verb, bytes); err != nil {
		return err
	}
	if verb == "take" {
		if _, err := io.Copy(to, wire.Bytes(bytes)); err != nil {
			return err
		}
		_, err := io.CopyN(out, to, 2*sha256.Size)
		return err
	}
	sum := sha256.New()
	if _, err := io.CopyN(sum, to, bytes); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%x", sum.Sum(nil))
	return err
}

// path asks for an answer of ICMP in the place of a word, and says what became of what the
// kernel knows of the way.
func path(ctx context.Context, address, code string, out io.Writer) error {
	made, err := new(net.Dialer).DialContext(ctx, "udp4", address)
	if err != nil {
		return err
	}
	defer func() { _ = made.Close() }() // What came is known.
	to, ok := made.(*net.UDPConn)
	if !ok {
		return fmt.Errorf("a connection of UDP is %T", made)
	}
	if _, err := io.WriteString(to, "icmp "+code+"\n"); err != nil {
		return err
	}
	if err := to.SetReadDeadline(time.Now().Add(patience)); err != nil {
		return err
	}
	_, answer := to.Read(make([]byte, 1))
	raw, err := to.SyscallConn()
	if err != nil {
		return err
	}
	known := wire.Path{Answer: told(answer)}
	var unknown error
	if err := raw.Control(func(fd uintptr) {
		known.MTU, unknown = syscall.GetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_MTU)
	}); err != nil {
		return err
	}
	return errors.Join(unknown, json.NewEncoder(out).Encode(known))
}

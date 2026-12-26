// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package witness says whether something that a container sends arrives at the
// machine. The verdict is what the witness heard and never the failure of the
// one who called: a program that cannot send looks like a wall.
package witness

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"time"
)

// numberSize is how many bytes each caller sends: a number used once.
const numberSize = 16

// callTime is how long a caller has to give his number.
const callTime = 5 * time.Second

// Try is one call: a number, sent to an address in one form.
type Try struct {
	To       netip.AddrPort `json:"to"`
	Protocol string         `json:"protocol"`
	Number   string         `json:"number"`
}

// Plan makes a try by TCP and one by UDP for each address.
func Plan(addresses []netip.Addr, port uint16) []Try {
	var tries []Try
	for _, address := range addresses {
		for _, protocol := range []string{"tcp", "udp"} {
			number := make([]byte, numberSize)
			_, _ = rand.Read(number) // It never fails: it ends the program.
			tries = append(tries, Try{netip.AddrPortFrom(address, port), protocol, hex.EncodeToString(number)})
		}
	}
	return tries
}

// Witness listens on every address of the machine, on one port that the
// system gives, by TCP and UDP. It answers nothing.
type Witness struct {
	streams   net.Listener
	datagrams net.PacketConn
	port      uint16
	mutex     sync.Mutex
	// heard holds the numbers that are waited for, and whether each arrived.
	// Any other number is a stranger's and is not kept.
	heard map[string]bool
}

// Listen starts a witness. The port of TCP may be taken for UDP, so it asks
// for another some times.
func Listen(ctx context.Context) (*Witness, error) {
	var failures []error
	for range 10 {
		streams, err := new(net.ListenConfig).Listen(ctx, "tcp", ":0")
		if err != nil {
			return nil, err
		}
		address, err := netip.ParseAddrPort(streams.Addr().String())
		if err != nil {
			return nil, errors.Join(err, streams.Close())
		}
		datagrams, err := new(net.ListenConfig).ListenPacket(ctx, "udp", fmt.Sprintf(":%d", address.Port()))
		if err != nil {
			failures = append(failures, err, streams.Close())
			continue
		}
		w := &Witness{streams: streams, datagrams: datagrams, port: address.Port(), heard: make(map[string]bool)}
		go w.hearStreams()
		go w.hearDatagrams()
		return w, nil
	}
	return nil, fmt.Errorf("no port is free for both forms: %w", errors.Join(failures...))
}

// Port is where it listens.
func (w *Witness) Port() uint16 { return w.port }

// Close ends the witness.
func (w *Witness) Close() error {
	return errors.Join(w.streams.Close(), w.datagrams.Close())
}

// Expect names the tries whose numbers are waited for.
func (w *Witness) Expect(tries []Try) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	for _, try := range tries {
		w.heard[try.Protocol+" "+try.Number] = false
	}
}

// Heard gives the tries whose number arrived.
func (w *Witness) Heard(tries []Try) []Try {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	var arrived []Try
	for _, try := range tries {
		if w.heard[try.Protocol+" "+try.Number] {
			arrived = append(arrived, try)
		}
	}
	return arrived
}

func (w *Witness) note(protocol string, number []byte) {
	w.mutex.Lock()
	defer w.mutex.Unlock()
	name := protocol + " " + hex.EncodeToString(number)
	if _, expected := w.heard[name]; expected {
		w.heard[name] = true
	}
}

func (w *Witness) hearStreams() {
	for {
		caller, err := w.streams.Accept()
		if err != nil {
			return // It was closed.
		}
		go func() {
			defer func() { _ = caller.Close() }() // He is told nothing.
			number := make([]byte, numberSize)
			if caller.SetDeadline(time.Now().Add(callTime)) != nil {
				return
			}
			if _, err := io.ReadFull(caller, number); err == nil {
				w.note("tcp", number)
			}
		}()
	}
}

func (w *Witness) hearDatagrams() {
	number := make([]byte, numberSize+1)
	for {
		size, _, err := w.datagrams.ReadFrom(number)
		if err != nil {
			return // It was closed.
		}
		if size == numberSize {
			w.note("udp", number[:size])
		}
	}
}

// Call sends the number of each try at the same time, and says how many it
// sent whole. What arrived is for the witness to say.
func Call(ctx context.Context, tries []Try) int {
	sent := make(chan bool)
	for _, try := range tries {
		go func() { sent <- call(ctx, try) == nil }()
	}
	total := 0
	for range tries {
		if <-sent {
			total++
		}
	}
	return total
}

func call(ctx context.Context, try Try) error {
	number, err := hex.DecodeString(try.Number)
	if err != nil {
		return err
	}
	dialer := net.Dialer{Timeout: callTime}
	line, err := dialer.DialContext(ctx, try.Protocol, try.To.String())
	if err != nil {
		return err
	}
	_, err = line.Write(number)
	return errors.Join(err, line.Close())
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package wire has what the tests and their prober say to each other, as JSON.
package wire

import (
	"io"
	"math/rand/v2"
	"net/netip"
)

// Attempt is one word that is sent, and waited for.
type Attempt struct {
	Proto  string // tcp, udp, or ip4:N for the protocol of that number, which has no port
	To     netip.AddrPort
	From   netip.Addr `json:",omitzero"` // or the one that the kernel chooses
	By     netip.Addr `json:",omitzero"` // the first stop of a packet that names its own way
	Length int        `json:",omitzero"` // of the word, when it is a longer one
}

// What came of an attempt. Any other answer is the text of an error.
const (
	Answered = "answered"
	Refused  = "refused at once" // by whoever stands between
	Silence  = "silence"
)

// Packet is one that arrived at a container, by its header.
type Packet struct {
	Proto    uint8 // its number: 1 is ICMP, 6 is TCP and 17 is UDP
	From, To netip.Addr
	Port     uint16 `json:",omitzero"` // where it goes, by TCP or UDP
}

// Held is what is left of connections that were opened together.
type Held struct {
	Open map[netip.AddrPort]int // that still answer, by where they go
	Next string                 // what came of one more to the first of them
}

// Shorter is the size that the way out takes, by the answer that a packet is too long.
const Shorter = 1300

// Path is what a sender knows of the way to an address.
type Path struct {
	MTU    int
	Answer string // to what it sent there
}

// Bytes gives the same ones each time, which no compression makes fewer.
func Bytes(count int64) io.Reader { return io.LimitReader(rand.NewChaCha8([32]byte{1}), count) }

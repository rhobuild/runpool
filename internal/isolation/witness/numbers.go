// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package witness

import (
	"encoding/hex"
	"net/netip"
	"sync"
)

// numbers are those that a witness awaits. Any other is a stranger's, and is not kept.
type numbers struct {
	mu      sync.Mutex
	awaited map[string]awaited
}

type awaited struct {
	over    string        // the family of its address
	arrived chan struct{} // closed once it did
}

// await is for numbers that nobody was given yet: one that came before it is lost.
func (n *numbers) await(tries []Try) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, try := range tries {
		n.awaited[try.Number] = awaited{family(try.To.Addr()), make(chan struct{})}
	}
}

// note keeps that a number arrived.
func (n *numbers) note(number []byte) {
	n.mu.Lock()
	defer n.mu.Unlock()
	one, known := n.awaited[hex.EncodeToString(number)]
	if known && !one.came() {
		close(one.arrived)
	}
}

func (a awaited) came() bool {
	select {
	case <-a.arrived:
		return true
	default:
		return false
	}
}

// arrival is closed when the number arrives.
func (n *numbers) arrival(number string) <-chan struct{} {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.awaited[number].arrived
}

// over says whether a number is awaited over a family.
func (n *numbers) over(family string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, one := range n.awaited {
		if one.over == family {
			return true
		}
	}
	return false
}

// told says of each number whether it arrived.
func (n *numbers) told() map[string]bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	all := make(map[string]bool, len(n.awaited))
	for number, one := range n.awaited {
		all[number] = one.came()
	}
	return all
}

// forget awaits the numbers of these tries no more.
func (n *numbers) forget(tries []Try) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, try := range tries {
		delete(n.awaited, try.Number)
	}
}

func family(of netip.Addr) string {
	if of.Is4() {
		return "IPv4"
	}
	return "IPv6"
}

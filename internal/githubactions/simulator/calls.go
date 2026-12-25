// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// Call is one request that GitHub received.
type Call struct {
	Route Route
	// Address is the one that its secret was given for, such as acme/app,
	// and is empty before there is one.
	Address string
	// Set names the set that it is about, and is empty when it is about
	// none. Another address may have a set of the same name.
	Set string
	At  time.Time
}

// Calls gives what was received, in its order, whatever was answered. A test
// asks by it what the product did after what: that nothing follows the end of
// a session, for one.
func (g *GitHub) Calls() []Call {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.calls)
}

func (g *GitHub) receive(route Route, c *call) {
	received := Call{Route: route, Address: g.grantOf(c).address, At: time.Now()}
	if s := g.setOf(c); s != nil {
		received.Address, received.Set = s.address, s.name
	}
	g.calls = append(g.calls, received)
}

// setOf is the set that a call is about: the one whose queue its token opens,
// or the one that its path names at the address of its token. It does not say
// that the token still serves.
func (g *GitHub) setOf(c *call) *scaleSet {
	k := g.grantOf(c)
	if k.session != nil {
		return k.session.set
	}
	for _, s := range g.sets {
		if s.address == k.address && strconv.Itoa(s.id) == c.PathValue("set") {
			return s
		}
	}
	return nil
}

// grantOf is what the secret of a call was given for, whatever its scheme.
func (g *GitHub) grantOf(c *call) grant {
	_, secret, _ := strings.Cut(c.Header.Get("Authorization"), " ")
	return g.grants[secret]
}

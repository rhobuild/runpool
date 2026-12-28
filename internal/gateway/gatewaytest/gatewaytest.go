// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package gatewaytest lends tests the gateway of a job with no kernel under it: the program of its
// image for internal/engine/enginetest. It holds a policy in memory, and takes a later one as the
// real one does.
package gatewaytest

import (
	"bufio"
	"context"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// Gateways are all that start from one image. Its fields are set before the first of them does.
type Gateways struct {
	Form     int           // the one of the policy that they say they take, or zero for that of gateway
	Installs time.Duration // from the first policy of a gateway to its word that it is ready
	// Meets is where a test keeps a later policy from its gateway: it comes before each one, which
	// is not taken when it gives another code than 0. The context ends with the gateway.
	Meets func(ctx context.Context, p enginetest.Process, next gateway.Policy) (code int)

	mu         sync.Mutex
	holds      map[netip.Prefix]gateway.Policy // what each kernel holds, by the network of its job
	early, old int
}

// Program is that of the image, which gives a gateway its first policy or a later one.
func (g *Gateways) Program(ctx context.Context, p enginetest.Process) int {
	line, err := bufio.NewReader(p.In).ReadBytes('\n')
	if err != nil {
		return 1
	}
	policy, err := gateway.DecodePolicy(line)
	switch {
	case err != nil:
		return protocol.OtherForm
	case slices.Equal(p.Arguments, []string{"policy"}):
		return g.takes(ctx, p, policy)
	}
	if protocol.Say(p.Out, protocol.Word{Word: "of a later gateway"}) != nil { // which is not that it is ready
		return 1
	}
	select {
	case <-time.After(g.Installs):
	case <-ctx.Done():
		return 0
	}
	g.mu.Lock()
	if g.holds == nil {
		g.holds = map[netip.Prefix]gateway.Policy{}
	}
	g.holds[policy.Job] = policy
	g.mu.Unlock()
	ready := protocol.Word{Word: protocol.Ready, Policy: g.Form}
	if ready.Policy == 0 {
		ready.Policy = gateway.PolicyVersion
	}
	if protocol.Say(p.Out, ready) != nil {
		return 1
	}
	<-ctx.Done() // It does not hear the word to end.
	return 0
}

// takes brings a later policy, and goes on when nobody waits for it any more.
func (g *Gateways) takes(ctx context.Context, p enginetest.Process, next gateway.Policy) int {
	if g.Meets != nil {
		if code := g.Meets(ctx, p, next); code != 0 {
			return code
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	switch held, there := g.holds[next.Job]; {
	case !there:
		g.early++
		return 1
	case gateway.Late(next.Asked, held.Asked):
		g.old++
		return 1
	}
	g.holds[next.Job] = next
	return 0
}

// Of gives the policy that the gateway on the network of a job holds.
func (g *Gateways) Of(job netip.Prefix) gateway.Policy {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.holds[job]
}

// Refused is how many policies came before the first one of their gateway was in force, and how
// many were asked for before the one that it held.
func (g *Gateways) Refused() (early, old int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.early, g.old
}

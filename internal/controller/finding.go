// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/labels"
)

// unheard is after how long an engine that does not say its networks is taken for silent.
const unheard = 30 * time.Second

// rules are what a gateway goes by: the network by which it leads out, and what a job reaches there.
type rules struct {
	uplink engine.Network
	reach  egress.Reach
}

func (r rules) equal(other rules) bool {
	return r.uplink.Range == other.uplink.Range && sameReach(r.reach, other.reach)
}

func sameReach(a, b egress.Reach) bool {
	return slices.Equal(a.Denied, b.Denied) && slices.Equal(a.Allowed, b.Allowed) && slices.Equal(a.Closed, b.Closed)
}

// finding is what one look at the networks found, and never changes.
type finding struct {
	asked  time.Time // when the look began
	err    error     // why the networks are not known, and then the next three say nothing
	uplink engine.Network
	reach  map[string]egress.Reach // as source.allowed has the profiles, and "" is of any that the file has not
	others []netip.Prefix          // the networks of the machine that are not of its engine
	next   chan struct{}           // closed when another finding takes its place
}

// of gives the rules for the jobs of a profile. One that left the file opens nothing, whatever it
// opened when a job of it began, since nobody allows that any more. One that has other capitals there
// is the same.
func (f *finding) of(profile string) rules {
	reach, there := f.reach[labels.Fold(profile)]
	if !there {
		reach = f.reach[""]
	}
	return rules{f.uplink, reach}
}

// same says whether another one says nothing new. Of two that failed the first stays, so that a
// reason that changes each time is no news.
func (f *finding) same(other *finding) bool {
	if f.err != nil || other.err != nil {
		return f.err != nil && other.err != nil
	}
	return f.uplink == other.uplink && slices.Equal(f.others, other.others) && maps.EqualFunc(f.reach, other.reach, sameReach)
}

// source is what rules are made of: the engine and the machine as they are, and what the configuration
// says of their networks.
type source struct {
	engine   networked
	machine  func(ctx context.Context) (hostnet.Networks, error)
	instance string // whose uplink it is

	denied  []netip.Prefix
	allowed map[string][]netip.Prefix // by the name of a profile in the form of labels.Fold
	open    bool                      // private networks are, to the jobs of every profile
}

func sourceOf(e networked, instance string, c config.Network, profiles []config.Profile) source {
	s := source{engine: e, instance: instance, denied: c.DenyCIDRs, allowed: map[string][]netip.Prefix{}, open: c.UnsafePrivateNetworks}
	for _, p := range profiles {
		s.allowed[labels.Fold(p.Name)] = p.AllowPrivateCIDRs
	}
	return s
}

// read asks for all that rules are made of. A list that cannot be whole is an error, and so is one
// that no gateway takes. The engine is first, since the first question for an uplink makes it, and
// the machine is then on it.
func (n source) read(ctx context.Context) *finding {
	f := &finding{asked: time.Now(), next: make(chan struct{})}
	var ranges []netip.Prefix
	var machine hostnet.Networks
	if f.uplink, ranges, f.err = n.ofEngine(ctx); f.err != nil {
		return f
	}
	if machine, f.err = n.machine(ctx); f.err != nil {
		return f
	}
	reach := map[string]egress.Reach{}
	all := egress.Machine{Own: machine.Own, Networks: machine.Others, Engine: ranges, Open: n.open}
	for name, allowed := range n.allowed {
		if reach[name], f.err = n.reach(all, allowed); f.err != nil {
			return f
		}
	}
	all.Open = false
	if reach[""], f.err = n.reach(all, nil); f.err != nil {
		return f
	}
	f.reach = reach
	f.others = slices.DeleteFunc(slices.Clone(machine.Others), func(one netip.Prefix) bool {
		return slices.ContainsFunc(ranges, func(of netip.Prefix) bool { return of.Bits() <= one.Bits() && of.Contains(one.Addr()) })
	})
	return f
}

// ofEngine asks the engine for the uplink and for the ranges of all its networks.
func (n source) ofEngine(ctx context.Context) (uplink engine.Network, ranges []netip.Prefix, err error) {
	ctx, enough := context.WithTimeoutCause(ctx, unheard, fmt.Errorf("the engine did not say its networks in %s", unheard))
	defer enough()
	uplink, err = n.engine.Uplink(ctx, n.instance)
	if err == nil {
		ranges, err = n.engine.Ranges(ctx)
	}
	switch {
	case err != nil && ctx.Err() != nil:
		err = context.Cause(ctx) // An engine says only that the time was over.
	case err == nil && !slices.Contains(ranges, uplink.Range):
		err = errors.New("the engine leaves the uplink of Runpool out of its networks, so it may leave out others")
	}
	return uplink, ranges, err
}

// reach gives what a job may reach on a machine, as its gateway takes it.
func (n source) reach(all egress.Machine, allowed []netip.Prefix) (egress.Reach, error) {
	reach, err := all.Reach(n.denied, allowed)
	if err != nil {
		return egress.Reach{}, err
	}
	if err := gateway.CheckReach(reach); err != nil {
		return egress.Reach{}, fmt.Errorf("no gateway can close the networks of the machine: %w", err)
	}
	return reach, nil
}

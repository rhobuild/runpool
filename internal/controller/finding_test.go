// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/runners"
)

// leaving is an engine that leaves the uplink out of its networks.
type leaving struct {
	networked
	uplink netip.Prefix
}

func (e leaving) Ranges(ctx context.Context) ([]netip.Prefix, error) {
	all, err := e.networked.Ranges(ctx)
	return slices.DeleteFunc(all, func(one netip.Prefix) bool { return one == e.uplink }), err
}

// TestAnEngineThatLeavesOutItsUplinkIsNotBelieved, since it may leave out others.
func TestAnEngineThatLeavesOutItsUplinkIsNotBelieved(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		if f := o.networks.read(o.Context()); f.err != nil {
			o.Fatal(f.err)
		}
		o.engine.Place(engine.KindNetwork, "of a build", nil)
		o.networks.engine = leaving{o.engine, o.uplink().Range}
		if f := o.networks.read(o.Context()); f.err == nil || !strings.Contains(f.err.Error(), "leaves the uplink of Runpool out") {
			o.Errorf("it is read as %v, with %v", f.reach, f.err)
		}
	})
}

// TestRulesByAnotherUplinkAreOthers, though all that a job reaches there is the same.
func TestRulesByAnotherUplinkAreOthers(t *testing.T) {
	t.Parallel()
	one := rules{uplink: engine.Network{ID: "a", Range: lan}}
	if !one.equal(rules{uplink: engine.Network{ID: "b", Range: lan}}) || one.equal(rules{uplink: engine.Network{ID: "a", Range: branch}}) {
		t.Error("rules are told apart by the name of their uplink, and not by its range")
	}
}

// TestAListThatIsNotKnownClosesTheMachine at once, by whichever part of it, and one that is read
// opens it again.
func TestAListThatIsNotKnownClosesTheMachine(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		breaks func(o *office) (mend func())
		after  time.Duration
		says   string
	}{
		"the machine does not say it": {func(o *office) func() {
			o.breaks(errMachine)
			return func() { o.breaks(nil) }
		}, 0, errMachine.Error()},
		"it is read well and is empty": {func(o *office) func() {
			o.answers(hostnet.Networks{})
			return func() { o.moves(lan) }
		}, 0, "the list of the networks of the machine has no range of IPv4"},
		"it is read well and has no network": {func(o *office) func() {
			o.moves()
			return func() { o.moves(lan) }
		}, 0, "the list of the networks of the machine has no range of IPv4"},
		"the engine refuses": {func(o *office) func() {
			return o.engine.Break(enginetest.Ranges, enginetest.Always(engine.ErrUnavailable))
		}, 0, engine.ErrUnavailable.Error()},
		"the engine is silent": {func(o *office) func() {
			return o.engine.Break(enginetest.Uplink, enginetest.Never())
		}, unheard, "the engine did not say its networks in 30s"},
		"the engine has none for its uplink": {func(o *office) func() {
			o.engine.LoseRange(o.uplink().ID)
			return nil
		}, 0, "has no IPv4 range"},
		"no gateway takes so long a one": {func(o *office) func() {
			all := []netip.Prefix{lan}
			for i := range 70_000 { // with room between them, so that no two are one
				all = append(all, netip.PrefixFrom(netip.AddrFrom4([4]byte{byte(20 + i>>15), byte(i >> 7), byte(i << 1), 0}), 24))
			}
			o.moves(all...)
			return func() { o.moves(lan) }
		}, 0, "no gateway can close the networks of the machine: the policy takes"},
	} {
		t.Run(name, func(t *testing.T) {
			open(t, nil, func(o *office) {
				o.is("on a network", "")
				mend := c.breaks(o)
				o.told()
				passes(c.after)
				o.is("once the list is not known", networksUnread)
				if text := o.judged.row().Admission.Message; !strings.Contains(text, c.says) || strings.Contains(text, "\n") {
					o.Errorf("it says %q", text)
				}
				if _, _, err := o.networks.Reach(runners.Runner{ID: 7, Name: "r7", Profile: "plain"}); err == nil || !strings.Contains(err.Error(), c.says) {
					o.Errorf("a runner that begins hears %v", err)
				}
				if mend == nil {
					return
				}
				mend()
				passes(again)
				o.is("once it is read", "")
			})
		})
	}
}

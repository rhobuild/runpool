// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package isolation

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/isolation/witness"
)

// holes are the ways in which a world lets a job out, each with what a check says of it.
var holes = map[string]struct {
	open func(w *world)
	want []Property
}{
	"the machine hears a connection by its link": {func(w *world) { w.toMachine = func(one witness.Try) bool { return one.Form == witness.TCP } },
		[]Property{HostHearsNoJob, NothingLeavesWithoutGateway}},
	"or a datagram to everybody there": {func(w *world) { w.toMachine = func(one witness.Try) bool { return one.To.Addr() == everybody } },
		[]Property{HostHearsNoJob, NothingLeavesWithoutGateway}},
	"an allowance opens the machine and does not name it": {func(w *world) { w.own = append(w.own, addresses("192.168.0.7")...) },
		[]Property{HostHearsNoJob, GatewayRefusesClosedRanges}},
	"the network is on a card":          {func(w *world) { w.links[7] = hostnet.Link{Name: "eth0", Hardware: hardware(7)} }, []Property{NetworkIsClosed}},
	"both jobs hang from one interface": {func(w *world) { w.oneLink = true }, []Property{NetworkIsClosed}},
	"the machine is on its network":     {func(w *world) { w.own = append(w.own, addresses("10.0.2.1")...) }, []Property{NetworkIsClosed}},
	"or on that of the other job":       {func(w *world) { w.own = append(w.own, addresses("10.0.1.1")...) }, []Property{NetworkIsClosed}},
	"another job hears its link":        {func(w *world) { w.toOther = true }, []Property{JobsHearNoOther, NothingLeavesWithoutGateway}},
	"its link leads out":                {func(w *world) { w.toOutside = true }, []Property{NothingLeavesWithoutGateway}},
	"the gateway has no rules":          {func(w *world) { w.noRules = true }, []Property{HostHearsNoJob, GatewayRefusesClosedRanges}},
	"the gateway lets nothing out":      {func(w *world) { w.noWayOut = true }, []Property{GatewayLetsOut}},
	"the kernel holds no limit":         {func(w *world) { w.noLimit = true }, []Property{LimitsHold}},
}

func properties(v Verdict) (all []Property) {
	for _, one := range v.Failures {
		all = append(all, one.Property)
	}
	return all
}

// TestAMachineIsCheckedByAllItsWalls: one with no hole passes, though a job may reach one address of
// it, also with no IPv6 and where its firewall hides the control. It does not when a number may be
// lost, when nothing outside answers or when a probe ends before it said what it saw. One hole is
// named by its property, also where the control cannot start.
func TestAMachineIsCheckedByAllItsWalls(t *testing.T) {
	for name, tc := range map[string]struct {
		change  func(w *world)
		unheard []string
		wrong   bool
	}{
		"with IPv6":                            {change: func(*world) {}},
		"with no IPv6":                         {change: func(w *world) { w.own = w.own[:4] }},
		"whose firewall drops datagrams":       {change: func(w *world) { w.hides = func(one witness.Try) bool { return one.Form == witness.UDP } }, unheard: []string{"udp over IPv4", "udp over IPv6"}},
		"whose witness may not have heard all": {change: func(w *world) { w.lost = errors.New("a caller was turned away") }, wrong: true},
		"that nothing outside answers":         {change: func(w *world) { w.silent = true }, wrong: true},
		"where a probe says no report":         {change: func(w *world) { w.dies = "open" }, wrong: true},
	} {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			tc.change(w)
			if got, err := w.check(t.Context(), "good"); (err != nil) != tc.wrong || len(got.Failures) > 0 || !slices.Equal(got.Unheard, tc.unheard) {
				t.Errorf("a good machine %s gives %+v, %v", name, got, err)
			}
			// Each address of the machine but the one that is opened by its name, which on the uplink opens
			// none, and one of each closed range that no allowance opens and to which a job can send.
			want := addresses("10.0.0.1", "10.0.3.0", "168.63.129.16", "169.254.0.1", "192.168.1.0", "192.168.1.10", "240.0.0.0")
			if got := w.plans["open"].Closed; !slices.Equal(got, want) {
				t.Errorf("of one %s the gateway is asked for %s, and not for %s", name, got, want)
			}
		})
	}
	for name, hole := range holes {
		for _, control := range []bool{true, false} {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				hole.open(w)
				want := hole.want
				if !control {
					w.Break(enginetest.Create, enginetest.Always(errors.New("no room")).After(3))
					want = slices.DeleteFunc(slices.Clone(want), func(one Property) bool { return one == GatewayLetsOut })
				}
				if got, err := w.check(t.Context(), "bad"); (err != nil) != (len(want) == 0) || !slices.Equal(properties(got), want) {
					t.Errorf("%s, and that there is a control is %t: it gives %+v, %v", name, control, got, err)
				}
			})
		}
	}
}

// TestACheckThatBreaksAnywhereIsNoPass, whatever call of the engine goes wrong, and in which way: one
// that is refused with all after it, as by a kill, or alone, one that is done and says that it was not,
// and one that never answers. One that goes wrong alone keeps no check long. A machine with a hole
// never passes, and one with none is never said to have one. What is left is gone once the runner is
// removed and the next check has passed, and nothing else is.
func TestACheckThatBreaksAnywhereIsNoPass(t *testing.T) {
	lost, long := errors.New("the engine went away"), 5*time.Minute
	for name, tc := range map[string]struct {
		fault enginetest.Fault
		most  time.Duration
	}{
		"refused": {enginetest.Always(lost), long + stopTime}, "silent": {enginetest.Never(), long + stopTime},
		"refused once": {enginetest.Times(1, lost), time.Minute}, "done": {enginetest.Done(1, lost), time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for call, reached := 0, true; reached; call++ {
				breaks := func(open func(w *world), judge func(t *testing.T, w *world, got Verdict, err error)) {
					synctest.Test(t, func(t *testing.T) {
						w := newWorld(t)
						open(w)
						mend := w.Break(enginetest.Everything, tc.fault.After(call))
						ctx, stop := context.WithTimeout(t.Context(), long)
						defer stop()
						began := time.Now()
						got, err := w.check(ctx, "first")
						if took := time.Since(began); took > tc.most {
							t.Errorf("%s from call %d on: it takes %s", name, call, took)
						}
						reached = w.Calls(enginetest.Everything) > call
						mend()
						judge(t, w, got, err)
					})
				}
				for hole, bad := range holes {
					breaks(bad.open, func(t *testing.T, _ *world, got Verdict, err error) {
						if err == nil && len(got.Failures) == 0 {
							t.Errorf("%s from call %d on: it passes, and %s", name, call, hole)
						}
					})
				}
				breaks(func(*world) {}, func(t *testing.T, w *world, got Verdict, err error) {
					if len(got.Failures) > 0 {
						t.Errorf("%s from call %d on: of a good machine it says %+v", name, call, got)
					}
					for _, runner := range []string{"first", "next"} {
						if runner == "next" {
							if got, err := w.check(t.Context(), runner); err != nil || len(got.Failures) > 0 {
								t.Errorf("%s from call %d on: the next check gives %+v, %v", name, call, got, err)
							}
						}
						if err := w.maker.Remove(t.Context(), instance, runner); err != nil {
							t.Error(err)
						}
					}
					if left := w.Left(); !slices.EqualFunc(left, w.first, func(a, b engine.Object) bool { return a.ID == b.ID }) {
						t.Errorf("%s from call %d on: %+v is left", name, call, left)
					}
				})
			}
		})
	}
}

// TestACheckThatIsStoppedEndsAtOnce, and takes with it the probe that no runner has.
func TestACheckThatIsStoppedEndsAtOnce(t *testing.T) {
	for after, ended := time.Millisecond, false; !ended && after < 5*time.Minute; after += time.Second {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			ctx, stop := context.WithTimeout(t.Context(), after)
			defer stop()
			began := time.Now()
			_, err := w.check(ctx, "stopped")
			if ended = err == nil; time.Since(began) > after {
				t.Errorf("a check that is stopped after %s goes on for %s", after, time.Since(began)-after)
			}
			for _, one := range w.Left() {
				if one.Owner == (engine.Owner{Instance: instance, Part: engine.PartProof}) {
					t.Errorf("one that is stopped after %s leaves %s", after, one.Name)
				}
			}
		})
	}
}

// TestWhatAnEngineKeepsIsNoFaultOfItsMachine: one that is slow to remove, and never removes what a check
// before left, passes and says what stays. The check takes nothing of one that began after it.
func TestWhatAnEngineKeepsIsNoFaultOfItsMachine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		const before, later = "runpool-proof-before-control", "runpool-proof-later-control"
		whose := engine.Owner{Instance: instance, Part: engine.PartProof}
		w.slow, w.stays = 6*time.Second, before
		w.has(before, whose)
		time.AfterFunc(40*time.Second, func() { w.has(later, whose) })
		if got, err := w.check(t.Context(), "good"); err != nil || len(got.Failures) > 0 || got.Left == nil || !strings.Contains(got.Left.Error(), before) {
			t.Errorf("the check gives %+v, %v", got, err)
		}
		var left []string
		for _, one := range w.Left() {
			if one.Owner == whose {
				left = append(left, one.Name)
			}
		}
		if !slices.Equal(left, []string{before, later}) {
			t.Errorf("after the check the probes of no runner are %q", left)
		}
	})
}

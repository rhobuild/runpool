// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// TestTheRowHasTheMomentOfTheLastTrouble, also when the state took no word of the end of the one before.
func TestTheRowHasTheMomentOfTheLastTrouble(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		o.breaks(errMachine)
		o.told()
		mend := o.store.Break(statetest.Writes, statetest.Always(errDisk))
		passes(5 * time.Minute)
		o.breaks(nil)
		passes(rereads)
		o.breaks(errMachine)
		began := time.Now()
		o.told()
		mend()
		passes(again)
		if row := o.written(r); row.GatewayErrorSince.Before(began.Add(-time.Millisecond)) || row.GatewayError == "" {
			o.Errorf("its row says %q since %s before", row.GatewayError, began.Sub(row.GatewayErrorSince))
		}
	})
}

// TestAWordOfBeforeIsTakenBack by the next controller, also when the state did not take that at once.
func TestAWordOfBeforeIsTakenBack(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		o.breaks(errMachine)
		o.told()
		o.stop()
		o.breaks(nil)
		o.judged = o.judged.restart()
		mend := o.store.Break(statetest.Writes, statetest.Always(errDisk))
		o.starts()
		passes(rereads)
		if o.written(r).GatewayError == "" {
			o.Error("its row says nothing, and nobody could write that")
		}
		mend()
		passes(rereads)
		if why := o.written(r).GatewayError; why != "" {
			o.Errorf("its row still says %q", why)
		}
	})
}

// TestAReasonThatIsOver is not that of what comes later.
func TestAReasonThatIsOver(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		o.breaks(errMachine)
		o.told()
		o.breaks(nil)
		passes(rereads)
		o.meets("r1", takes(time.Minute))
		o.moves(lan, branch)
		o.told()
		if why := o.written(r).GatewayError; strings.Contains(why, errMachine.Error()) {
			o.Errorf("while it takes a list, its row says %q", why)
		}
		passes(time.Minute)
		_, err := o.maker.EndGateway(o.Context(), o.store.Instance(), "r1")
		o.must(err)
		o.moves(lan)
		o.told()
		if why := o.written(r).GatewayError; why != alone+"its gateway ended" {
			o.Errorf("once it is gone, its row says %q", why)
		}
	})
}

// TestTheRowSaysThatAGatewayIsGone, and why, whatever was lost on the way there. No later
// controller says anything else, or says it again.
func TestTheRowSaysThatAGatewayIsGone(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		goes func(o *office) runners.Runner
		says string
	}{
		"it was ended": {func(o *office) runners.Runner {
			r := o.begins("r1", "plain")
			o.breaks(errMachine)
			o.told()
			passes(bears)
			return r
		}, "its gateway was ended after 10 minutes: the networks of the machine are not known: " + errMachine.Error()},
		"the answer to its end was lost": {func(o *office) runners.Runner {
			r := o.begins("r1", "plain")
			o.engine.Break(enginetest.Remove, enginetest.Done(1, engine.ErrUnavailable))
			o.breaks(errMachine)
			o.told()
			passes(bears + again)
			return r
		}, "the networks of the machine are not known: " + errMachine.Error()},
		"the answer to its end was lost, and the list came back": {func(o *office) runners.Runner {
			r := o.begins("r1", "plain")
			o.engine.Break(enginetest.Remove, enginetest.Done(1, engine.ErrUnavailable))
			o.breaks(errMachine)
			began := time.Now()
			o.told()
			passes(bears - time.Since(began))
			o.breaks(nil)
			passes(2 * again)
			o.breaks(errMachine)
			return r
		}, "the networks of the machine are not known: " + errMachine.Error()},
		"the state never had it": {func(o *office) runners.Runner {
			r := o.begins("r1", "plain")
			mend := o.store.Break(statetest.Writes, statetest.Always(errDisk))
			o.breaks(errMachine)
			o.told()
			passes(bears)
			o.ended("while the state takes nothing", r, true)
			o.stop()
			mend()
			o.restart(time.Hour)
			passes(lastTry + rests)
			return r
		}, "the networks of the machine are not known: " + errMachine.Error()},
		"the state did not say that the runner registered": {func(o *office) runners.Runner {
			r := o.adds("r1", "plain")
			mend := o.store.Break(statetest.Reads, statetest.Always(errDisk))
			o.makes(r)
			o.told()
			o.breaks(errMachine)
			o.told()
			passes(bears)
			mend()
			passes(again)
			return r
		}, "its gateway was ended after 10 minutes: the networks of the machine are not known: " + errMachine.Error()},
		"it ended while no controller ran": {func(o *office) runners.Runner {
			r := o.begins("r1", "plain")
			o.breaks(errMachine)
			o.told()
			o.stop()
			_, err := o.maker.EndGateway(o.Context(), o.store.Instance(), "r1")
			o.must(err)
			o.breaks(nil)
			o.restart(0)
			passes(rereads)
			o.breaks(errMachine)
			return r
		}, "the networks of the machine are not known: " + errMachine.Error()},
		"it ended by itself": {func(o *office) runners.Runner {
			r := o.begins("r1", "plain")
			_, err := o.maker.EndGateway(o.Context(), o.store.Instance(), "r1")
			o.must(err)
			asked := o.engine.Calls(enginetest.Owned)
			for _, others := range [][]netip.Prefix{{lan, branch}, {lan}, {lan, branch}} {
				o.moves(others...)
				o.told()
				passes(time.Hour)
			}
			if now := o.engine.Calls(enginetest.Owned); now != asked+1 { // A runner gets no other.
				o.Errorf("the engine is asked for it %d times", now-asked)
			}
			o.breaks(errMachine)
			return r
		}, "its gateway ended"},
	} {
		t.Run(name, func(t *testing.T) {
			open(t, nil, func(o *office) {
				r := c.goes(o)
				o.ended("in the end", r, true)
				for range 3 {
					if why := o.written(r).GatewayError; why != alone+c.says {
						o.Errorf("its row says %q; want %q", why, alone+c.says)
					}
					o.restart(time.Hour)
					passes(time.Minute)
					if told := o.logged("runner=r1"); told != 0 {
						o.Errorf("the next controller logs it %d times", told)
					}
				}
			})
		})
	}
}

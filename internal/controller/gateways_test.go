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
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// TestAGatewayThatIsToldInTimeStays, and its row is clear again.
func TestAGatewayThatIsToldInTimeStays(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ breaks, mends func(o *office) }{
		"the list is read again": {func(o *office) { o.breaks(errMachine) }, func(o *office) { o.breaks(nil) }},
		"it takes it again":      {func(o *office) { o.meets("r1", refuses(1)) }, func(o *office) { o.meets("r1", nil) }},
	} {
		t.Run(name, func(t *testing.T) {
			open(t, nil, func(o *office) {
				r := o.begins("r1", "plain")
				for range 3 { // Each trouble has its own ten minutes.
					c.breaks(o)
					o.moves(lan, branch)
					o.told()
					passes(8 * time.Minute)
					if why := o.written(r).GatewayError; why == "" {
						o.Error("its row says nothing")
					}
					c.mends(o)
					passes(time.Minute)
					o.closes("once it is told", r, branch)
					o.moves(lan)
					o.meets("r1", takes(time.Minute))
					o.told()
					if why := o.written(r).GatewayError; why != "" { // also while it is given another list
						o.Errorf("its row still says %q", why)
					}
					passes(time.Minute)
					o.meets("r1", nil)
				}
			})
		})
	}
}

// TestAGatewayThatHangsHoldsNoOther, and no job that starts.
func TestAGatewayThatHangsHoldsNoOther(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		o.begins("r1", "plain")
		other := o.begins("r2", "plain")
		o.meets("r1", silent)
		o.moves(lan, branch)
		o.told()
		o.closes("while one hangs", other, branch)
		o.is("while one hangs", "")
		o.closes("from its start", o.begins("r3", "plain"), branch)
		o.moves(lan, branch, depot)
		o.told()
		o.closes("at the next change", other, branch, depot)
	})
}

// TestAGatewayThatRefusesIsAskedSeldom, since each time costs a program: also when its row cannot be
// written, and while another list comes each second.
func TestAGatewayThatRefusesIsAskedSeldom(t *testing.T) {
	t.Parallel()
	for name, comes := range map[string]func(o *office, i int){
		"the state refuses":            func(*office, int) {},
		"a list comes with each piece": func(o *office, i int) { o.moves([][]netip.Prefix{{lan, branch}, {lan, depot}}[i%2]...) },
	} {
		t.Run(name, func(t *testing.T) {
			open(t, nil, func(o *office) {
				r := o.begins("r1", "plain")
				o.meets("r1", refuses(1))
				o.store.Break(statetest.Writes, statetest.Always(errDisk))
				o.moves(lan, branch)
				for i := range int(bears / rests) {
					o.news <- struct{}{}
					comes(o, i)
					passes(rests)
				}
				if came := o.policies(r); came[0] < 10 || came[0] > 20 {
					o.Errorf("%d policies came in ten minutes", came[0])
				}
				comes(o, 0)
				o.told()
				o.ended("with another list after its last try", r, true)
			})
		})
	}
}

// TestALostAnswerIsNoAnswer: the gateway may hold either policy, so it is given the last one,
// also when that is the one that it had before.
func TestALostAnswerIsNoAnswer(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		mend := o.engine.Break(enginetest.Run, enginetest.Done(1<<20, engine.ErrUnavailable))
		o.moves(lan, branch)
		o.told()
		o.closes("after the lost one", r, branch)
		o.moves(lan)
		mend()
		o.told()
		o.closes("back on one network", r)
	})
}

// TestEachTroubleBeginsWithAShortWait, however long the one before went on.
func TestEachTroubleBeginsWithAShortWait(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		o.meets("r1", refuses(1))
		o.moves(lan, branch)
		o.told()
		passes(5 * time.Minute)
		o.meets("r1", nil)
		passes(rereads)
		o.engine.Break(enginetest.Run, enginetest.Times(1, engine.ErrUnavailable))
		o.moves(lan, depot)
		o.told()
		o.closes("two seconds later", r, depot)
	})
}

// TestAfterARestartEachGatewayIsToldOnce, since nobody knows what it holds, and wherever in the
// work the restart falls it ends up with the last list.
func TestAfterARestartEachGatewayIsToldOnce(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		all := []runners.Runner{o.begins("r1", "plain"), o.begins("r2", "opens")}
		for _, others := range [][]netip.Prefix{{lan}, {lan, branch}} {
			o.stop()
			o.moves(others...)
			o.restart(time.Minute)
			passes(time.Hour)
			if came := o.policies(all...); came[0] != 1 || came[1] != 1 {
				o.Errorf("%d policies came after a restart", came)
			}
		}
		o.closes("in the end", all[0], branch)
	})
	for at := range 8 {
		open(t, nil, func(o *office) {
			r := o.begins("r1", "plain")
			o.meets("r1", takes(5*time.Second))
			o.moves(lan, branch)
			o.news <- struct{}{}
			passes(time.Duration(at) * time.Second)
			o.meets("r1", nil)
			o.restart(0)
			passes(time.Minute)
			o.closes("in the end", r, branch)
			if why := o.written(r).GatewayError; why != "" {
				o.Errorf("its row says %q", why)
			}
		})
	}
}

// TestAnEndThatFailsIsAskedAgain until the gateway is gone, or has the networks after all.
func TestAnEndThatFailsIsAskedAgain(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		mend := o.engine.Break(enginetest.Remove, enginetest.Always(engine.ErrUnavailable))
		o.breaks(errMachine)
		o.told()
		passes(bears + time.Minute)
		o.breaks(nil)
		o.moves(lan, branch)
		passes(2 * again)
		o.closes("once the list is read", r, branch)
		if why := o.written(r).GatewayError; why != "" {
			o.Errorf("its row still says %q", why)
		}
		o.breaks(errMachine)
		o.told()
		passes(bears + time.Minute)
		o.ended("while the engine refuses", r, false)
		if why := o.written(r).GatewayError; !strings.Contains(why, "; and a try to end it failed: ") {
			o.Errorf("its row says %q", why)
		}
		mend()
		passes(again)
		o.ended("once it does not", r, true)
		if told := o.logged("is not ended, though its time is over"); told != 2 {
			o.Errorf("that it was not ended is logged %d times", told)
		}
	})
}

// TestARunnerThatEndsWhileItsGatewayIsTold is no trouble, and nothing more is asked for it, though
// its gateway may be there for a while.
func TestARunnerThatEndsWhileItsGatewayIsTold(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		o.meets("r1", silent)
		o.moves(lan, branch)
		o.told()
		o.must(o.maker.Stop(o.Context(), o.store.Instance(), "r1"))
		o.must(o.store.Update(o.Context(), func(tx *state.Tx) error { return tx.MarkRunnerFinished(r.ID, state.End{}) }))
		passes(rereads)
		asked := o.engine.Calls(enginetest.Owned)
		o.breaks(errMachine)
		passes(time.Hour)
		if now := o.engine.Calls(enginetest.Owned); now != asked {
			o.Errorf("the engine is asked %d times more", now-asked)
		}
		if why := o.written(r).GatewayError; why != "" || o.logged("runner=r1") != 0 {
			o.Errorf("its row says %q, and the log %s", why, o.said.String())
		}
	})
}

// TestARunnerThatBeginsAgainHasOneWhoTendsIt.
func TestARunnerThatBeginsAgainHasOneWhoTendsIt(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.adds("r1", "plain")
		_, _, err := o.networks.Reach(r)
		o.must(err)
		o.told()
		o.makes(r)
		o.told()
		o.moves(lan, branch)
		o.told()
		passes(rereads)
		o.closes("in the end", r, branch)
		if came := o.policies(r); came[0] != 1 {
			o.Errorf("%d policies came for one change", came[0])
		}
		o.breaks(errMachine)
		o.told()
		o.breaks(nil)
		o.moves(lan, depot)
		o.told()
		passes(rereads)
		if came := o.policies(r); came[0] != 1 {
			o.Errorf("%d policies came for the change after a list that was not known", came[0])
		}
	})
}

// TestATroubleAfterAListThatWasTaken has a short wait and its own reason, though another list came
// while the gateway took that one.
func TestATroubleAfterAListThatWasTaken(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		takesOne := func(next netip.Prefix) { // after it refused for a while
			o.meets("r1", refuses(1))
			o.moves(lan, branch)
			o.told()
			passes(5 * time.Minute)
			o.meets("r1", takes(rereads))
			for o.policies(r); o.policies(r)[0] == 0; {
				passes(time.Second)
			}
			o.moves(lan, next)
			o.told()
		}
		takesOne(depot)
		o.meets("r1", refuses(1))
		o.policies(r)
		passes(2 * rereads)
		if came := o.policies(r); came[0] < 5 {
			o.Errorf("the list after it is given %d times", came[0])
		}
		o.meets("r1", nil)
		passes(rereads)
		takesOne(depot)
		passes(rereads) // so that it is given the next one
		_, err := o.maker.EndGateway(o.Context(), o.store.Instance(), "r1")
		o.must(err)
		passes(2 * rereads)
		if why := o.written(r).GatewayError; why != alone+"its gateway ended" {
			o.Errorf("once it is gone, its row says %q", why)
		}
	})
}

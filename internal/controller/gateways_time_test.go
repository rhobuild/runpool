// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// TestAfterTenMinutesTheGatewayEnds and not before, whatever keeps the networks from it. Its job
// works on with no network, and the row says why. Another job loses nothing.
func TestAfterTenMinutesTheGatewayEnds(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		breaks func(o *office)
		says   string
		both   bool // no gateway is told
		most   int  // of the policies that come to it
	}{
		"the list cannot be read": {func(o *office) { o.breaks(errMachine) }, errMachine.Error(), true, 0},
		"it refuses":              {func(o *office) { o.meets("r1", refuses(1)) }, "its program ended with 1", false, 20},
		"it hangs":                {func(o *office) { o.meets("r1", silent) }, "its program did not answer in 1m30s", false, 10},
		"it takes another form":   {func(o *office) { o.meets("r1", refuses(protocol.OtherForm)) }, "the gateway takes another form of the policy", false, 1},
	} {
		t.Run(name, func(t *testing.T) {
			open(t, nil, func(o *office) {
				r, other := o.begins("r1", "plain"), o.begins("r2", "plain")
				c.breaks(o)
				o.moves(lan, branch)
				began := time.Now()
				o.told()
				passes(9 * time.Minute)
				o.ended("after nine minutes", r, false)
				if row := o.written(r); !strings.Contains(row.GatewayError, c.says) || row.GatewayErrorSince.Sub(began) > 2*time.Minute {
					o.Errorf("its row says %q since %s", row.GatewayError, row.GatewayErrorSince.Sub(began))
				}
				passes(bears - time.Since(began) + 2*rests)
				o.ended("after ten", r, true)
				o.ended("after ten", other, c.both)
				o.breaks(nil)
				passes(time.Hour)
				o.ended("in the end", r, true)
				if row := o.written(r); !strings.Contains(row.GatewayError, "its job goes on with no network: ") || !strings.Contains(row.GatewayError, c.says) {
					o.Errorf("its row says %q", row.GatewayError)
				}
				if came := o.policies(r); came[0] > c.most {
					o.Errorf("%d policies came to it", came[0])
				}
				if !c.both {
					o.closes("in the end", other, branch)
				}
				if told := o.logged("was ended, and the job goes on with no network\" runner=r1"); told != 1 {
					o.Errorf("its end is logged %d times", told)
				}
			})
		})
	}
}

// TestTheTimeOfAGatewayGoesOnOverARestart, and one that is over leaves it one more try.
func TestTheTimeOfAGatewayGoesOnOverARestart(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r, heals := o.begins("r1", "plain"), o.begins("r2", "plain")
		o.breaks(errMachine)
		o.told()
		for range 3 {
			passes(2 * time.Minute)
			o.restart(time.Minute)
		}
		o.ended("after nine minutes", r, false)
		o.stop()
		passes(time.Hour)
		o.breaks(nil)
		o.moves(lan, branch)
		o.meets("r1", silent)
		o.restart(0)
		passes(lastTry + time.Second)
		o.ended("after one more try", r, true)
		o.closes("after one more try", heals, branch)
		if why := o.written(heals).GatewayError; why != "" {
			o.Errorf("the row of the other says %q", why)
		}
		why := o.written(r).GatewayError
		o.restart(0)
		passes(time.Hour)
		if now := o.written(r).GatewayError; now != why || why == "" {
			o.Errorf("after the next restart its row says %q, and said %q", now, why)
		}
	})
}

// TestTheTimeCountsFromTheFirstReadingThatFailed, and from its beginning, also for a gateway that
// was told meanwhile. The row keeps to the first reason, though each reading has another.
func TestTheTimeCountsFromTheFirstReadingThatFailed(t *testing.T) {
	t.Parallel()
	for name, breaks := range map[string]func(o *office){
		"the machine does not say them": func(o *office) { o.breaks(errMachine) },
		"the engine is silent":          func(o *office) { o.engine.Break(enginetest.Uplink, enginetest.Never()) },
	} {
		t.Run(name, func(t *testing.T) {
			open(t, nil, func(o *office) {
				r := o.begins("r1", "plain")
				o.meets("r1", takes(time.Minute))
				o.moves(lan, branch)
				o.told()
				breaks(o)
				began := time.Now()
				o.told()
				passes(2 * time.Minute)
				why := o.written(r).GatewayError
				o.breaks(errors.New("another reason"))
				passes(bears - time.Since(began) - rests)
				o.ended("before", r, false)
				if now := o.written(r).GatewayError; now != why || why == "" {
					o.Errorf("its row says %q, and said %q", now, why)
				}
				passes(2 * rests)
				o.ended("after ten minutes", r, true)
			})
		})
	}
}

// TestAJobReachesANetworkForTenMinutesAtMost, whatever its gateway did before and whatever fails.
func TestAJobReachesANetworkForTenMinutesAtMost(t *testing.T) {
	t.Parallel()
	slow := func(o *office) {
		o.meets("r1", takes(80*time.Second))
		o.moves(lan, depot)
		o.told()
		o.meets("r1", silent)
	}
	for name, begins := range map[string]func(o *office){
		"it hangs":                       func(o *office) { o.meets("r1", silent) },
		"it is slow, and then it hangs":  slow,
		"the state takes nothing either": func(o *office) { slow(o); o.store.Break(statetest.Writes, statetest.Always(errDisk)) },
	} {
		for _, restarts := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, and the controller begins again: %t", name, restarts), func(t *testing.T) {
				open(t, nil, func(o *office) {
					r := o.begins("r1", "plain")
					begins(o)
					o.moves(lan, depot, branch)
					began := time.Now()
					o.told()
					for range 3 {
						if passes(3 * time.Minute); restarts {
							o.restart(0)
						}
					}
					o.open(r, branch)
					// A new controller counts from the last moment that the state has, within a minute before.
					if long := time.Since(began); long < bears-rereads || long > bears+2*rests {
						o.Errorf("the job reached it for %s", long)
					}
				})
			})
		}
	}
}

// TestEachGatewayHasItsOwnTime, also after a restart: another that has been without the networks for
// longer takes nothing from it, and neither does the time before its runner began.
func TestEachGatewayHasItsOwnTime(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		first, second, well := o.begins("r1", "plain"), o.begins("r2", "plain"), o.begins("r3", "plain")
		began := time.Now()
		o.meets("r1", refuses(1))
		o.moves(lan, branch)
		o.told()
		passes(180*time.Second - time.Since(began))
		o.meets("r2", refuses(1))
		o.moves(lan, depot)
		o.told()
		passes(390*time.Second - time.Since(began))
		late := o.begins("r4", "plain")
		o.breaks(errMachine)
		o.restart(0)
		for _, one := range []struct {
			second time.Duration
			r      runners.Runner
			ended  bool
		}{
			{595, first, false}, {605, first, true}, {775, second, false}, {785, second, true},
			{925, well, false}, // The state knows for a minute at most less than is so.
			{985, late, false}, {995, late, true}, {1000, well, true},
		} {
			passes(one.second*time.Second - time.Since(began))
			o.ended(fmt.Sprintf("after %d seconds", one.second), one.r, one.ended)
		}
	})
}

// TestAControllerThatWasAway for long counts that time too, and gives one try.
func TestAControllerThatWasAway(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		o.breaks(errMachine)
		o.moves(lan, branch)
		o.restart(2 * time.Hour)
		if long := o.open(r, branch); long < lastTry-2*rests || long > lastTry+2*rests {
			o.Errorf("the job reached it for %s more", long)
		}
	})
}

// TestAListThatComesAtTheLastMoment is given to a gateway in the time that it needs, and not in
// what is left.
func TestAListThatComesAtTheLastMoment(t *testing.T) {
	t.Parallel()
	for _, before := range []time.Duration{20 * time.Second, 2 * time.Second, time.Millisecond} {
		t.Run(before.String(), func(t *testing.T) {
			open(t, nil, func(o *office) {
				r := o.begins("r1", "plain")
				o.breaks(errMachine)
				began := time.Now()
				o.news <- struct{}{}
				passes(bears - before - time.Since(began))
				o.moves(lan, branch)
				o.meets("r1", takes(29*time.Second))
				o.breaks(nil)
				o.news <- struct{}{}
				passes(30 * time.Second)
				o.closes("in the end", r, branch)
			})
		})
	}
}

// TestOneLastTryIsAll, though another list comes while a gateway hangs in it.
func TestOneLastTryIsAll(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		o.meets("r1", silent)
		began := time.Now()
		for i := 0; time.Since(began) < bears+lastTry+2*rests; i++ {
			o.moves([][]netip.Prefix{{lan, branch}, {lan, depot}}[i%2]...)
			o.news <- struct{}{}
			passes(rests)
		}
		o.ended("in the end", r, true)
	})
}

// TestAGatewayThatIsStillToComeHasNoTrouble, however long the start of its capsule takes.
func TestAGatewayThatIsStillToComeHasNoTrouble(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.adds("r1", "plain")
		passes(rereads)
		if why := o.written(r).GatewayError; why != "" {
			o.Errorf("before it says that it begins, its row says %q", why)
		}
		uplink, reach, err := o.networks.Reach(r)
		o.must(err)
		o.moves(lan, branch)
		o.told()
		passes(2*bears - 2*rests) // which is the moment of a heartbeat
		if why := o.written(r).GatewayError; why != "" || o.logged("runner=r1") != 0 {
			o.Errorf("its row says %q, and the log %s", why, o.said.String())
		}
		o.meets("r1", refuses(1))
		o.works(r, uplink, reach)
		passes(bears - rereads)
		o.ended("nine minutes after it is there", r, false)
		o.meets("r1", nil)
		passes(rereads)
		o.closes("in the end", r, branch)
	})
}

// TestAGatewayThatComesAfterItsTime ends too, though there was none when that was over.
func TestAGatewayThatComesAfterItsTime(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.adds("r1", "plain")
		uplink, reach, err := o.networks.Reach(r)
		o.must(err)
		o.breaks(errMachine)
		o.told()
		passes(bears + rereads)
		o.works(r, uplink, reach)
		passes(2 * again)
		o.ended("once it came", r, true)
	})
}

// TestAMomentThatIsStillToCome in a row is of a clock that was set back, and gives no more time.
func TestAMomentThatIsStillToCome(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		o.breaks(errMachine)
		o.told()
		o.stop()
		o.must(o.store.Update(o.Context(), func(tx *state.Tx) error { return tx.SetGatewayError(r.ID, "no answer", time.Now().Add(day)) }))
		o.restart(0)
		passes(bears + rests)
		o.ended("after ten minutes", r, true)
	})
}

// TestAPolicyThatWasLostMayStillCome over a later one, once the clock was set back. So the later
// one is given again until the clock has passed the lost one, or the lost one has had its time.
func TestAPolicyThatWasLostMayStillCome(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		lost         int // so many calls, one after the other
		ahead, later time.Duration
		least, most  int // of the policies that come
	}{
		"nobody set the clock":              {1, 0, 0, 1, 1},
		"it was set back after the first":   {1, 0, -5 * time.Minute, 5, 7},
		"it was set back between two":       {2, 0, -5 * time.Minute, 5, 7},
		"it was far ahead and is set right": {1, 365 * day, 0, 10, 12},
	} {
		t.Run(name, func(t *testing.T) {
			open(t, nil, func(o *office) {
				r := o.begins("r1", "plain")
				for _, one := range []netip.Prefix{branch, depot} { // The second time is as the first.
					o.sets(c.ahead)
					o.engine.Break(enginetest.Run, enginetest.Times(c.lost, engine.ErrUnavailable))
					o.moves(lan, one)
					o.news <- struct{}{}
					passes(0)
					o.sets(c.later)
					passes(2 * rereads)
					if has := slices.Contains(o.judged.row().HostCIDRs, one); has != (c.most == 1) {
						o.Errorf("that the state has %s, while it may still come, is %t", one, has)
					}
					passes(time.Hour + rereads/2) // The next news come at no regular reading.
					if came := o.policies(r); came[0] < c.least || came[0] > c.most {
						o.Errorf("%d policies came", came[0])
					}
					o.closes("in the end", r, one)
					if last := o.judged.row().HostCIDRsAppliedAt; time.Since(last) > 2*rereads {
						o.Errorf("the state had the networks %s ago", time.Since(last))
					}
				}
			})
		})
	}
}

// TestAClockThatIsSetBackAfterALostCall has the policy given again, though another one was taken since.
func TestAClockThatIsSetBackAfterALostCall(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		o.engine.Break(enginetest.Run, enginetest.Times(1, engine.ErrUnavailable))
		o.moves(lan, branch)
		o.told()
		o.closes("before the clock is set back", r, branch)
		o.policies(r)
		o.sets(-5 * time.Minute)
		passes(2 * rereads)
		if came := o.policies(r); came[0] < 1 {
			o.Error("it is not given again, and the lost one could still come over it")
		}
		passes(time.Hour)
		if came := o.policies(r); came[0] > 6 {
			o.Errorf("%d more policies came", came[0])
		}
		o.sets(-10 * time.Minute)
		passes(time.Hour)
		if came := o.policies(r); came[0] != 0 {
			o.Errorf("%d policies came once none of the lost one could", came[0])
		}
	})
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// TestTheStoreHasTheNetworksOnceEachJobIsKeptOut of them, and those of the engine are not among them.
func TestTheStoreHasTheNetworksOnceEachJobIsKeptOut(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		has := func(when string, want ...netip.Prefix) time.Time {
			o.Helper()
			host := o.judged.row()
			if !slices.Equal(host.HostCIDRs, want) {
				o.Errorf("%s: the store has %v; want %v", when, host.HostCIDRs, want)
			}
			return host.HostCIDRsAppliedAt
		}
		has("with no job", lan)
		closed := netip.MustParsePrefix("10.8.0.0/16")
		o.moves(lan, closed)
		o.told()
		has("with one that was closed to each job already", lan, closed)
		o.breaks(errMachine)
		o.told()
		has("while nobody knows them", lan, closed)
		o.breaks(nil)
		passes(again)
		r := o.begins("r1", "plain")
		o.meets("r1", takes(time.Minute))
		uplink, err := o.engine.Uplink(o.Context(), o.store.Instance())
		o.must(err)
		o.moves(uplink.Range, lan, branch)
		o.told()
		before := has("while its gateway is told", lan, closed)
		passes(2 * rereads)
		first := has("once it has them", lan, branch)
		o.closes("then", r, branch)
		passes(rereads)
		if last := has("a minute later", lan, branch); !last.After(first) || !first.After(before) {
			o.Errorf("its moments are %s, %s and %s", before, first, last)
		}
	})
}

// TestNewsThatChangeNothingAreNotWritten: a machine whose containers come and go has them all day.
func TestNewsThatChangeNothingAreNotWritten(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		o.begins("r1", "plain")
		before, writes := o.judged.row().HostCIDRsAppliedAt, o.store.Calls(statetest.Writes)
		for range int(time.Hour / rests) {
			o.news <- struct{}{}
			passes(rests)
		}
		if n := o.store.Calls(statetest.Writes) - writes; n > int(time.Hour/rereads)+1 {
			o.Errorf("the state is written %d times in an hour", n)
		}
		if last := o.judged.row().HostCIDRsAppliedAt; last.Sub(before) < time.Hour-2*rereads {
			o.Errorf("its moment went on by %s in an hour", last.Sub(before))
		}
	})
}

// TestTheNetworksWaitForTheRows: before those are read nobody knows whether every gateway goes by them.
func TestTheNetworksWaitForTheRows(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		o.stop()
		o.moves(lan, branch)
		o.meets("r1", takes(rests))
		o.judged = o.judged.restart()
		mend := o.store.Break(statetest.Reads, statetest.Always(errDisk))
		o.starts()
		passes(rereads)
		mend()
		if has := o.judged.row().HostCIDRs; !slices.Equal(has, []netip.Prefix{lan}) {
			o.Errorf("before its gateway is told, the store has %v", has)
		}
		passes(2 * again)
		o.closes("once the rows are read", r, branch)
		if has := o.judged.row().HostCIDRs; !slices.Contains(has, branch) {
			o.Errorf("once its gateway is told, the store has %v", has)
		}
	})
}

// TestAGatewayThatIsGoneHoldsNoNetworkBack, since its job reaches none.
func TestAGatewayThatIsGoneHoldsNoNetworkBack(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		o.breaks(errMachine)
		o.told()
		passes(bears + time.Minute)
		o.ended("after ten minutes", r, true)
		o.breaks(nil)
		o.moves(lan, branch)
		o.told()
		passes(again)
		if has := o.judged.row().HostCIDRs; !slices.Contains(has, branch) {
			o.Errorf("the store has %v", has)
		}
	})
}

// TestARunnerThatComesWhileTheRowsAreRead is in none of them, and is not over.
func TestARunnerThatComesWhileTheRowsAreRead(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.adds("r1", "plain")
		o.must(o.store.Update(o.Context(), func(tx *state.Tx) error { return tx.MarkRunnerFinished(r.ID, state.End{}) }))
		holds, goesOn := make(chan struct{}), make(chan struct{})
		go func() {
			if err := o.store.Update(o.Context(), func(*state.Tx) error { close(holds); <-goesOn; return nil }); err != nil {
				o.Error(err)
			}
		}()
		<-holds
		o.news <- struct{}{}
		passes(rests + time.Millisecond) // The rows are asked for, and wait for that change.
		_, _, err := o.networks.Reach(r)
		o.must(err)
		close(goesOn)
		passes(time.Millisecond)
		o.networks.mu.Lock()
		defer o.networks.mu.Unlock()
		if o.networks.live[r.ID] == nil {
			o.Error("nobody tends its gateway")
		}
	})
}

// TestAStoreThatRefuses keeps no gateway from its networks, and has each word once it takes it.
func TestAStoreThatRefuses(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r, ends := o.begins("r1", "plain"), o.begins("r2", "plain")
		mend := o.store.Break(statetest.Writes, statetest.Always(errDisk))
		passes(5 * rereads)
		mend()
		o.meets("r2", refuses(1))
		mend = o.store.Break(statetest.Everything, statetest.Always(errDisk))
		o.moves(lan, branch)
		o.told()
		o.closes("with no store", r, branch)
		passes(bears)
		o.ended("with no store", ends, true)
		passes(rereads / 2) // and nothing has it write meanwhile
		mend()
		passes(again)
		if why := o.written(ends).GatewayError; !strings.Contains(why, "its gateway was ended after 10 minutes") {
			o.Errorf("its row says %q", why)
		}
		for _, what := range []string{"which runners live", "the state does not take what is so"} {
			if told := o.logged(what); told != 1 {
				o.Errorf("%q is logged %d times", what, told)
			}
		}
	})
}

// TestADiskThatHangsHoldsNobody: a change waits for it as long as it hangs, and meanwhile the
// networks are read, the gateways follow or end, and jobs start.
func TestADiskThatHangsHoldsNobody(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r, ends := o.begins("r1", "plain"), o.begins("r2", "plain")
		o.meets("r2", refuses(1))
		goesOn := o.store.Break(statetest.Commits, statetest.Hangs())
		passes(2 * rereads) // so that a change waits
		o.moves(lan, branch)
		o.told()
		o.closes("while the disk hangs", r, branch)
		passes(bears)
		o.ended("while the disk hangs", ends, true)
		if open, _ := o.judged.told(); !open {
			o.Error("no job starts while the disk hangs")
		}
		goesOn()
		passes(again)
		if why := o.written(ends).GatewayError; !strings.HasPrefix(why, alone) {
			o.Errorf("its row says %q", why)
		}
		if has := o.judged.row().HostCIDRs; !slices.Contains(has, branch) {
			o.Errorf("the store has %v", has)
		}
	})
}

// TestAHeartbeatIsNoLaterThanTheWords that come with it, though the disk hangs for minutes: the next
// controller gives no more time to a gateway whose trouble began meanwhile.
func TestAHeartbeatIsNoLaterThanTheWords(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		o.begins("r1", "plain")
		r := o.begins("r2", "plain")
		o.meets("r1", takes(2*time.Minute))
		o.moves(lan, branch)
		o.told()
		goesOn := o.store.Break(statetest.Commits, statetest.Hangs())
		passes(3 * time.Minute)
		o.breaks(errMachine)
		o.told()
		passes(5 * time.Minute)
		goesOn()
		o.restart(0)
		passes(bears - 5*time.Minute + rests)
		o.ended("ten minutes after the last list", r, true)
	})
}

// TestTheHeartbeatIsOfTheReading, also of one that failed. By then the row of each gateway that is
// without the networks says so, also while it is being told.
func TestTheHeartbeatIsOfTheReading(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		beats := func() (found state.Loop) {
			o.must(o.store.View(o.Context(), func(v *state.View) error {
				all, err := v.Loops()
				found = all[slices.IndexFunc(all, func(one state.Loop) bool { return one.Name == state.LoopNetwork })]
				return err
			}))
			return found
		}
		r := o.begins("r1", "plain")
		passes(rereads)
		if now := beats(); now.Error != "" || time.Since(now.LastHeartbeatAt) > rereads {
			o.Errorf("while all is well it is %+v", now)
		}
		o.meets("r1", takes(70*time.Second))
		o.moves(lan, branch)
		began := time.Now()
		o.told()
		if why := o.written(r).GatewayError; why != "" {
			o.Errorf("before the heartbeat the row of one that is being told says %q", why)
		}
		passes(rereads)
		o.told() // These news change nothing, and take no word back.
		if now, row := beats(), o.written(r); now.LastHeartbeatAt.Before(began) || row.GatewayError == "" || row.GatewayErrorSince.Sub(began).Abs() > time.Millisecond {
			o.Errorf("the heartbeat came %s after it began to be told, and its row says %q since %s after", now.LastHeartbeatAt.Sub(began), row.GatewayError, row.GatewayErrorSince.Sub(began))
		}
		passes(rereads)
		if why := o.written(r).GatewayError; why != "" {
			o.Errorf("once it took them its row still says %q", why)
		}
		passes(time.Until(beats().LastHeartbeatAt.Add(3 * rereads / 2)))
		o.breaks(errMachine)
		o.told() // The row has a word of it between two heartbeats, and puts the second one off by nothing.
		passes(rereads/2 + 2*again)
		if now := beats(); !strings.Contains(now.Error, errMachine.Error()) || time.Since(now.LastHeartbeatAt) > rereads/2 {
			o.Errorf("while the networks cannot be read it is %+v", now)
		}
		goesOn := o.stands()
		passes(5 * time.Minute)
		if now := beats(); time.Since(now.LastHeartbeatAt) < 4*time.Minute {
			o.Errorf("while the reading stands still it is %+v", now)
		}
		goesOn()
	})
}

// TestARunnerThatIsOver keeps no word from the row of another, though nobody could read yet that it is.
func TestARunnerThatIsOver(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r, over := o.begins("r1", "plain"), o.begins("r2", "plain")
		mend := o.store.Break(statetest.Reads, statetest.Always(errDisk))
		o.must(o.store.Update(o.Context(), func(tx *state.Tx) error { return tx.MarkRunnerFinished(over.ID, state.End{}) }))
		o.breaks(errMachine)
		o.told()
		passes(again)
		mend()
		if o.written(r).GatewayError == "" {
			o.Error("its row says nothing")
		}
	})
}

// TestAStopIsTheEndOfAllThatFollows: nothing is asked or said after it. It cuts what waits for the
// engine, and waits for what it began.
func TestAStopIsTheEndOfAllThatFollows(t *testing.T) {
	t.Parallel()
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		o.meets("r1", takes(time.Hour))
		o.moves(lan, branch)
		o.told()
		o.engine.Break(enginetest.Uplink, enginetest.Never())
		o.told() // so it stops in the middle of a look and of a call
		o.lingers = time.Second
		began := time.Now()
		o.stop()
		if long := time.Since(began); long != o.lingers {
			o.Errorf("the stop took %s, and who hears the news ended after %s", long, o.lingers)
		}
		o.is("after the stop", "")
		if why := o.written(r).GatewayError; why != "" || o.logged("level=WARN") != 0 {
			o.Errorf("the stop is told as %q, and in the log %s", why, o.said.String())
		}
		asked := o.engine.Calls(enginetest.Everything)
		passes(time.Hour)
		if now := o.engine.Calls(enginetest.Everything); now != asked {
			o.Errorf("the engine is asked %d times more", now-asked)
		}
	})
}

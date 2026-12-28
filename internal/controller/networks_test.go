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

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/runners"
)

var errMachine = errors.New("the kernel does not answer")

// TestANetworkThatComesIsClosedInALiveJob, and one that goes is closed no more. What the profile
// of a job opens stays open to it alone.
func TestANetworkThatComesIsClosedInALiveJob(t *testing.T) {
	open(t, nil, func(o *office) {
		plain, opens := o.begins("r1", "plain"), o.begins("r2", "opens")
		o.closes("at first", plain)
		o.moves(lan, branch, depot)
		o.told()
		o.closes("on three networks", plain, branch, depot)
		o.closes("on three networks", opens, depot)
		o.moves(lan)
		o.told()
		o.closes("on one again", plain)
		o.closes("on one again", opens)
		if came := o.policies(plain, opens); !slices.Equal(came, []int{2, 2}) {
			o.Errorf("%d policies came for two changes", came)
		}
		if moved := o.logged("the networks of the machine changed"); moved != 2 {
			o.Errorf("two changes are logged %d times", moved)
		}
	})
}

// TestANetworkOfTheEngineIsClosed, also to a job for which private networks are open, and at its
// own news.
func TestANetworkOfTheEngineIsClosed(t *testing.T) {
	open(t, func(o *office) { o.file.UnsafePrivateNetworks = true }, func(o *office) {
		r := o.begins("r1", "plain")
		o.engine.Place(engine.KindNetwork, "of a build", nil)
		passes(2 * rests)
		all, err := o.engine.Ranges(o.Context())
		o.must(err)
		network, _ := o.part(r, engine.PartNetwork)
		if closed := o.gateways.Of(network.Range).Reach.Closed; !slices.Contains(closed, all[len(all)-1]) || slices.Contains(closed, lan) {
			o.Errorf("of %v and %s it is kept out of %v", all, lan, closed)
		}
	})
}

// TestAnAddressThatTheMachineTakesIsClosed also to a job whose profile opens the network around it.
func TestAnAddressThatTheMachineTakesIsClosed(t *testing.T) {
	open(t, nil, func(o *office) {
		r := o.begins("r1", "opens")
		// The second time nothing else changes: the machine was given another address.
		for _, own := range []netip.Prefix{netip.MustParsePrefix("9.9.9.7/32"), netip.MustParsePrefix("9.9.9.8/32")} {
			o.answers(hostnet.Networks{Own: []netip.Prefix{own}, Others: []netip.Prefix{lan, branch}})
			o.told()
			network, _ := o.part(r, engine.PartNetwork)
			if denied := o.gateways.Of(network.Range).Reach.Denied; !slices.Equal(denied, []netip.Prefix{own}) {
				o.Errorf("with the machine at %s it is denied %v", own, denied)
			}
		}
	})
}

// TestAProfileThatLeftTheFileOpensNothing to a job of it that is alive.
func TestAProfileThatLeftTheFileOpensNothing(t *testing.T) {
	open(t, func(o *office) { o.file.UnsafePrivateNetworks = true }, func(o *office) {
		o.moves(lan, branch)
		o.told()
		r := o.begins("r1", "opens")
		o.closes("in the file", r)
		o.profiles = []config.Profile{{Name: "another", Shared: config.Shared{AllowPrivateCIDRs: []netip.Prefix{branch}}}}
		o.restart(0)
		o.closes("out of the file", r, branch)
		network, _ := o.part(r, engine.PartNetwork)
		if holds := o.gateways.Of(network.Range).Reach; !slices.Contains(holds.Closed, netip.MustParsePrefix("192.168.0.0/16")) {
			o.Errorf("private networks are open to it: %+v", holds)
		}
	})
}

// TestAProfileInOtherCapitalsIsTheSame: what it opens is open to its jobs, whichever capitals a row and
// the file have.
func TestAProfileInOtherCapitalsIsTheSame(t *testing.T) {
	open(t, nil, func(o *office) {
		o.moves(lan, branch, depot)
		o.told()
		r := o.begins("r1", "OPENS")
		o.closes("a job that begins", r, depot)
		o.profiles[1].Name = "Opens"
		o.restart(0)
		o.closes("after a restart", r, depot)
	})
}

// TestWhatTheOperatorDeniesIsDenied to every job, also to one whose profile left the file.
func TestWhatTheOperatorDeniesIsDenied(t *testing.T) {
	denied := []netip.Prefix{netip.MustParsePrefix("7.7.7.0/24")}
	open(t, func(o *office) { o.file.DenyCIDRs = denied }, func(o *office) {
		all := []runners.Runner{o.begins("r1", "plain"), o.begins("r2", "opens")}
		o.profiles = o.profiles[:1]
		o.moves(lan, branch)
		o.restart(0)
		for _, r := range all {
			network, _ := o.part(r, engine.PartNetwork)
			if holds := o.gateways.Of(network.Range).Reach.Denied; !slices.Equal(holds, denied) {
				o.Errorf("%s is denied %v", r.Name, holds)
			}
		}
	})
}

// TestAnUplinkThatIsMadeAnewIsGiven to whoever begins, when somebody removed the one of before.
func TestAnUplinkThatIsMadeAnewIsGiven(t *testing.T) {
	open(t, nil, func(o *office) {
		was := o.uplink()
		o.must(o.engine.Remove(o.Context(), was))
		o.engine.Place(engine.KindNetwork, "where it was", nil)
		o.told()
		now := o.uplink()
		if given, _, err := o.networks.Reach(o.adds("r1", "plain")); err != nil || given.ID != now.ID || given.Range != now.Range || now.Range == was.Range {
			o.Errorf("a runner is given %v, %v; there is %v, and there was %v", given, err, now, was)
		}
	})
}

// TestALostPieceOfNews costs a minute and no more.
func TestALostPieceOfNews(t *testing.T) {
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		o.moves(lan, branch)
		passes(rereads)
		o.closes("after a minute", r, branch)
	})
}

// TestNewsThatNobodyHeardAreRead as soon as somebody hears them again.
func TestNewsThatNobodyHeardAreRead(t *testing.T) {
	open(t, func(o *office) { o.file.UnsafePrivateNetworks = true }, func(o *office) {
		r := o.begins("r1", "plain")
		up := o.engine.Down(true) // which ends its news
		up()
		passes(rests)
		o.engine.Place(engine.KindNetwork, "of a build", nil)
		all, err := o.engine.Ranges(o.Context())
		o.must(err)
		passes(again)
		network, _ := o.part(r, engine.PartNetwork)
		if closed := o.gateways.Of(network.Range).Reach.Closed; !slices.Contains(closed, all[len(all)-1]) {
			o.Errorf("of %v it is kept out of %v", all, closed)
		}
	})
}

// TestAPolicyThatIsEqualIsNotSent: neither for a job that has just begun, nor for a network that
// was closed already, nor for a list in another order, nor for one that could not be read meanwhile.
func TestAPolicyThatIsEqualIsNotSent(t *testing.T) {
	open(t, nil, func(o *office) {
		o.moves(lan, branch, depot)
		o.told()
		r := o.begins("r1", "plain")
		for _, others := range [][]netip.Prefix{{depot, branch, lan}, {branch, depot, lan, netip.MustParsePrefix("10.8.0.0/16")}, {branch, depot}} {
			o.moves(others...)
			o.told()
		}
		o.breaks(errMachine)
		o.told()
		o.breaks(nil)
		passes(time.Hour)
		o.closes("in the end", r, branch, depot)
		if came := o.policies(r); came[0] != 0 {
			o.Errorf("it is given %d policies", came)
		}
	})
}

// TestAJobMadeDuringTheChange ends up with the later list, wherever the change falls.
func TestAJobMadeDuringTheChange(t *testing.T) {
	const installs = 8 * time.Second // the gateway, until it is ready
	for _, after := range []time.Duration{0, time.Millisecond, time.Second, installs - 1, installs, installs + 1, 2 * installs} {
		t.Run(after.String(), func(t *testing.T) {
			open(t, func(o *office) { o.gateways.Installs = installs }, func(o *office) {
				r := o.adds("r1", "plain")
				o.makes(r)
				passes(after)
				o.moves(lan, branch)
				o.told()
				passes(2 * installs)
				o.closes("in the end", r, branch)
			})
		})
	}
	t.Run("before there is a gateway", func(t *testing.T) {
		open(t, nil, func(o *office) {
			r := o.adds("r1", "plain")
			uplink, reach, err := o.networks.Reach(r)
			o.must(err)
			o.moves(lan, branch)
			o.told()
			passes(time.Minute)
			o.works(r, uplink, reach)
			passes(again)
			o.closes("in the end", r, branch)
		})
	})
}

// TestAnOldListBeginsNoJob, and neither does one that was never read.
func TestAnOldListBeginsNoJob(t *testing.T) {
	open(t, nil, func(o *office) {
		r := o.adds("r1", "plain")
		if _, _, err := newNetworks(o.engine, o.maker, o.file, o.profiles, o.store.Store, o.admission, o.log).Reach(r); err == nil {
			o.Error("a runner begins before the networks were read")
		}
		passes(time.Hour) // on the same networks, which are read again and again
		o.stop()
		passes(aging - rereads)
		if _, _, err := o.networks.Reach(r); err != nil {
			o.Error(err)
		}
		passes(rereads)
		if _, _, err := o.networks.Reach(r); err == nil {
			o.Errorf("a runner begins with a list of %s ago", aging)
		}
	})
}

// TestALoopThatStandsStill is not known by a failure, and only by the age of its last list. That
// begins no job, and ends the gateways after their ten minutes. The age is that of the beginning of
// the reading.
func TestALoopThatStandsStill(t *testing.T) {
	open(t, nil, func(o *office) {
		r := o.begins("r1", "plain")
		first := o.stands()
		began := time.Now()
		o.told()
		passes(rereads - time.Since(began))
		goesOn := o.stands()
		first()
		passes(aging - rereads - time.Since(began))
		o.is("after two minutes", "")
		passes(rereads)
		o.is("after three", networksUnread)
		passes(bears - rereads - time.Since(began))
		o.ended("after nine", r, false)
		if why := o.written(r).GatewayError; !strings.Contains(why, "have not been read for 3m") {
			o.Errorf("its row says %q", why)
		}
		passes(rereads)
		o.ended("after ten", r, true)
		goesOn()
		passes(rests)
		o.is("once it goes on", "")
	})
}

// TestAFloodOfNews costs one reading a second, and leaves each of twenty jobs with the last list.
func TestAFloodOfNews(t *testing.T) {
	open(t, nil, func(o *office) {
		var all []runners.Runner
		for i := range 20 {
			r := o.adds(fmt.Sprintf("r%d", i), "plain")
			o.meets(r.Name, takes(time.Duration(i)*time.Second))
			o.makes(r)
			all = append(all, r)
		}
		o.told()
		o.readings()
		const lasts = time.Minute
		for began, i := time.Now(), 0; time.Since(began) < lasts; i++ {
			o.moves([][]netip.Prefix{{lan}, {lan, branch}, {lan, branch, depot}}[i%3]...)
			o.news <- struct{}{}
			o.engine.Place(engine.KindNetwork, fmt.Sprintf("of the build %d", i), nil)
			passes(100 * time.Millisecond)
		}
		if n := o.readings(); n > int(lasts/rests)+1 {
			o.Errorf("%d readings in %s", n, lasts)
		}
		o.moves(lan, depot)
		o.told()
		passes(time.Minute)
		for _, r := range all {
			o.closes("in the end", r, depot)
		}
		o.policies(all...)
		passes(time.Hour)
		if came := o.policies(all...); slices.Max(came) != 0 {
			o.Errorf("%d more came once they had it", came)
		}
	})
}

// TestWhoeverTellsNoNewsIsAskedAgain, and the list is read each minute meanwhile.
func TestWhoeverTellsNoNewsIsAskedAgain(t *testing.T) {
	open(t, func(o *office) { o.deaf = errMachine }, func(o *office) {
		mend := o.engine.Break(enginetest.Changes, enginetest.Always(engine.ErrUnavailable))
		up := o.engine.Down(true)
		up()
		passes(time.Hour)
		o.is("with no news", "")
		if n := o.readings(); n < 60 || n > 200 {
			o.Errorf("%d readings in an hour", n)
		}
		for _, whose := range []string{"the machine", "its container engine"} {
			if told := o.logged("no news come of the networks of " + whose); told != 1 {
				o.Errorf("that %s tells no news is logged %d times", whose, told)
			}
		}
		o.mu.Lock()
		o.deaf = nil
		o.mu.Unlock()
		mend()
		passes(rereads)
		o.readings()
		o.told()
		o.engine.Place(engine.KindNetwork, "of a build", nil)
		passes(2 * rests)
		if n := o.readings(); n != 2 {
			o.Errorf("two pieces of news are read %d times", n)
		}
		passes(rereads) // so that they are heard for a while
		o.mu.Lock()
		o.deaf = errMachine
		o.mu.Unlock()
		o.told()
		if told := o.logged("no news come of the networks of the machine"); told != 2 {
			o.Errorf("the second time that the machine tells no news, that is logged %d times in all", told)
		}
	})
}

// TestALongListIsLoggedInFewWords: a machine may have a route to each network of the internet.
func TestALongListIsLoggedInFewWords(t *testing.T) {
	open(t, nil, func(o *office) {
		all := []netip.Prefix{lan}
		for i := range 5000 {
			all = append(all, netip.PrefixFrom(netip.AddrFrom4([4]byte{9, byte(i >> 8), byte(i), 0}), 24))
		}
		o.moves(all...)
		o.told()
		if n := o.said.Len(); o.logged("9.0.0.0/24 9.0.1.0/24") != 1 || o.logged("and 4990 more") != 1 || n > 2000 {
			o.Errorf("it is logged in %d bytes", n)
		}
	})
}

// TestAStopIsTheEndOfAllThatFollows: nothing is asked or said after it. It cuts what waits for the
// engine, and waits for what it began.
func TestAStopIsTheEndOfAllThatFollows(t *testing.T) {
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

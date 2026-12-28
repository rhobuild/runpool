// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/gateway/gatewaytest"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// renew gives the runner r1 of the instance "one" a reach.
func (s *stage) renew(ctx context.Context, reach egress.Reach) (bool, error) {
	return s.maker.Renew(ctx, "one", "r1", s.job.Uplink, reach)
}

// TestALiveJobTakesAnotherPolicy from a controller that did not begin it, and no other
// job does, whichever name it shares.
func TestALiveJobTakesAnotherPolicy(t *testing.T) {
	g := &gatewaytest.Gateways{}
	lead(t, g, func(t *testing.T, s *stage) {
		first := s.begin(t, "one", "r1")
		s.Place(engine.KindNetwork, "of no part", engine.Owner{Instance: "one", Runner: "r1"}.Labels())
		others := []began{s.begin(t, "one", "r2"), s.begin(t, "two", "r1")}
		guide := s.its(t, "one", "r1", engine.PartGateway)
		first.leaves()
		if _, err := first.ends(); !errors.Is(err, context.Canceled) {
			t.Fatalf("a controller that stops says %v", err)
		}
		// Neither what is of another runner answers, nor what is of another kind.
		s.maker.Engine = deaf{s.Engine, func(of engine.Owner) bool { return ofAll(of) || of.Part == "" }}
		for _, reach := range []egress.Reach{denies("9.9.9.0/24"), denies("8.8.8.0/24"), denies("8.8.8.0/24")} {
			if renewed, err := s.renew(t.Context(), reach); err != nil || !renewed {
				t.Fatalf("it is renewed %t, %v", renewed, err)
			}
			want := gateway.Policy{Version: gateway.PolicyVersion, Asked: time.Now().UnixNano(), Job: s.its(t, "one", "r1", engine.PartNetwork).Range, Uplink: s.job.Uplink.Range, Reach: reach}
			if got := s.policy(t, g, "one", "r1"); !reflect.DeepEqual(got, want) {
				t.Errorf("its gateway holds %+v, want %+v", got, want)
			}
			<-time.After(time.Second) // The clock of a bubble goes on for no work.
		}
		for _, other := range [][2]string{{"one", "r2"}, {"two", "r1"}} {
			if got := s.policy(t, g, other[0], other[1]); !reflect.DeepEqual(got.Reach, s.job.Reach) {
				t.Errorf("the gateway of %s of %s holds %+v", other[1], other[0], got)
			}
		}
		if now := s.its(t, "one", "r1", engine.PartGateway); now.ID != guide.ID || !now.State.Running {
			t.Errorf("the gateway was %s and is %s, which runs %t", guide.ID, now.ID, now.State.Running)
		}
		s.maker.Engine = deaf{s.Engine, ofAll}
		if state, err := s.maker.Stay(t.Context(), "one", "r1", s.tell()); err != nil || state.Code != 7 {
			t.Errorf("the job ended with %d, %v", state.Code, err)
		}
		for _, other := range others {
			other.goesOn(t)
		}
	})
}

// TestAPolicyThatAGatewayDoesNotTakeIsAnError that says why, and which one is for good.
func TestAPolicyThatAGatewayDoesNotTakeIsAnError(t *testing.T) {
	ends := func(code int, why string) func(context.Context, enginetest.Process, gateway.Policy) int {
		return func(_ context.Context, p enginetest.Process, _ gateway.Policy) int {
			fmt.Fprint(p.Errors, why)
			return code
		}
	}
	for name, c := range map[string]struct {
		g     *gatewaytest.Gateways
		form  bool
		says  string
		calls int // of the program
	}{
		"its kernel refuses":          {&gatewaytest.Gateways{Meets: ends(1, "runpool-helper: no room\n")}, false, "the policy of r1: its program ended with 1: runpool-helper: no room", 1},
		"it takes another form":       {&gatewaytest.Gateways{Meets: ends(protocol.OtherForm, "runpool-helper: the form\n")}, true, ": its program ended with 80: runpool-helper: the form", 1},
		"it said that it has another": {&gatewaytest.Gateways{Form: gateway.PolicyVersion + 1}, true, ": 2, and this controller gives 1", 0},
		"it says more than is read":   {&gatewaytest.Gateways{Meets: ends(1, strings.Repeat("\xff", 1<<20))}, false, "\uFFFD (cut)", 1},
	} {
		t.Run(name, func(t *testing.T) {
			lead(t, c.g, func(t *testing.T, s *stage) {
				job := s.begin(t, "one", "r1")
				renewed, err := s.renew(t.Context(), denies("9.9.9.0/24"))
				if renewed || err == nil || !strings.HasSuffix(err.Error(), c.says) || errors.Is(err, ErrOtherForm) != c.form {
					t.Fatalf("it is renewed %t, %.200v", renewed, err)
				}
				if said := err.Error(); len(said) > 4*protocol.MaxLine || !utf8.ValidString(said) {
					t.Errorf("it is told in %d bytes, whole %t", len(said), utf8.ValidString(said))
				}
				if calls := s.Calls(enginetest.Run); calls != c.calls {
					t.Errorf("its program ran %d times", calls)
				}
				job.goesOn(t)
			})
		})
	}
}

// TestAGatewayIsRenewedOnceItIsReady: until then it writes its first rules.
func TestAGatewayIsRenewedOnceItIsReady(t *testing.T) {
	g := &gatewaytest.Gateways{Installs: 20 * time.Second}
	lead(t, g, func(t *testing.T, s *stage) {
		job := s.begin(t, "one", "r1")
		renewed, err := s.renew(t.Context(), denies("9.9.9.0/24"))
		if early, _ := g.Refused(); err != nil || !renewed || early != 0 {
			t.Errorf("it is renewed %t, %v, and %d came too early", renewed, err, early)
		}
		if got := s.policy(t, g, "one", "r1"); !reflect.DeepEqual(got.Reach, denies("9.9.9.0/24")) {
			t.Errorf("its gateway holds %+v", got)
		}
		job.goesOn(t)
	})
	g = &gatewaytest.Gateways{Installs: time.Hour}
	lead(t, g, func(t *testing.T, s *stage) {
		job := s.begin(t, "one", "r1")
		began := time.Now()
		renewed, err := s.renew(t.Context(), denies("9.9.9.0/24"))
		if renewed || err == nil || time.Since(began) > findTime || s.Calls(enginetest.Run) != 0 {
			t.Errorf("after %s it is renewed %t, %v", time.Since(began), renewed, err)
		}
		job.leaves()
		if _, err := job.ends(); err == nil {
			t.Error("a job began with no gateway")
		}
	})
}

// TestARunnerWithNoGatewayThatRunsOwesNothing, whenever that one went.
func TestARunnerWithNoGatewayThatRunsOwesNothing(t *testing.T) {
	stop := func(t *testing.T, s *stage) {
		if err := s.Stop(t.Context(), s.its(t, "one", "r1", engine.PartGateway).ID); err != nil {
			t.Error(err)
		}
	}
	remove := func(t *testing.T, s *stage) {
		if err := s.Remove(t.Context(), s.its(t, "one", "r1", engine.PartGateway)); err != nil {
			t.Error(err)
		}
	}
	begin := func(t *testing.T, s *stage) { s.begin(t, "one", "r1") }
	for name, c := range map[string]struct {
		before, between, during func(t *testing.T, s *stage)
		installs                time.Duration
	}{
		"there is none": {before: func(*testing.T, *stage) {}},
		"it is created and not started": {before: func(t *testing.T, s *stage) {
			if _, err := s.Create(t.Context(), s.maker.gateway(s.job)); err != nil {
				t.Fatal(err)
			}
		}},
		"it ended":                     {before: func(t *testing.T, s *stage) { begin(t, s); stop(t, s) }},
		"it ends after the look":       {before: begin, between: stop},
		"it is removed after the look": {before: begin, between: remove},
		"it ends before it is ready":   {before: begin, between: stop, installs: time.Hour},
		"it ends in the middle":        {before: begin, during: stop},
		"it is removed in the middle":  {before: begin, during: remove},
	} {
		t.Run(name, func(t *testing.T) {
			lead(t, &gatewaytest.Gateways{Installs: c.installs, Meets: first(time.Minute)}, func(t *testing.T, s *stage) {
				c.before(t, s)
				if c.between != nil {
					s.maker.Engine = between{s.Engine, sync.OnceFunc(func() { c.between(t, s) })}
				}
				gone := make(chan struct{})
				time.AfterFunc(10*time.Second, func() { // while the program works
					defer close(gone)
					if c.during != nil {
						c.during(t, s)
					}
				})
				if renewed, err := s.renew(t.Context(), denies("9.9.9.0/24")); err != nil || renewed {
					t.Errorf("it is renewed %t, %v", renewed, err)
				}
				if c.installs > 0 && s.Calls(enginetest.Run) != 0 {
					t.Error("it is given a policy before it is ready")
				}
				<-gone
			})
		})
	}
}

// TestNoPolicyIsMadeForANetworkWithoutItsRange: the engine tells none of one that is being
// removed, or that has two.
func TestNoPolicyIsMadeForANetworkWithoutItsRange(t *testing.T) {
	lead(t, &gatewaytest.Gateways{}, func(t *testing.T, s *stage) {
		job := s.begin(t, "one", "r1")
		s.LoseRange(s.its(t, "one", "r1", engine.PartNetwork).ID)
		renewed, err := s.renew(t.Context(), denies("9.9.9.0/24"))
		if renewed || err == nil || !strings.Contains(err.Error(), "the policy of r1: the network of the job has no range of its own") || s.Calls(enginetest.Run) != 0 {
			t.Errorf("it is renewed %t, %v", renewed, err)
		}
		job.goesOn(t)
	})
}

// TestAnEngineThatIsSilentHasALimit, and is not taken for a gateway that went.
func TestAnEngineThatIsSilentHasALimit(t *testing.T) {
	for silent, c := range map[enginetest.Call]struct {
		long time.Duration
		says string
	}{
		enginetest.Owned:  {findTime, "the policy of r1: the engine did not answer in 30s"},
		enginetest.Output: {findTime, "the policy of r1: no word that the gateway is ready came in 30s"},
		enginetest.Run:    {renewTime, "the policy of r1: its program did not answer in 1m30s"},
	} {
		t.Run(string(silent), func(t *testing.T) {
			lead(t, &gatewaytest.Gateways{}, func(t *testing.T, s *stage) {
				job := s.begin(t, "one", "r1")
				mend := s.Break(silent, enginetest.Never())
				began := time.Now()
				if renewed, err := s.renew(t.Context(), denies("9.9.9.0/24")); renewed || err == nil || err.Error() != c.says || time.Since(began) != c.long {
					t.Errorf("after %s it is renewed %t, %v", time.Since(began), renewed, err)
				}
				began = time.Now()
				ctx, leave := context.WithTimeout(t.Context(), time.Second)
				defer leave()
				if renewed, err := s.renew(ctx, denies("9.9.9.0/24")); renewed || !errors.Is(err, context.DeadlineExceeded) || time.Since(began) != time.Second {
					t.Errorf("with a context that ended after %s it is renewed %t, %v", time.Since(began), renewed, err)
				}
				mend()
				job.goesOn(t)
			})
		})
	}
	t.Run("which says only that the time is over", func(t *testing.T) {
		lead(t, &gatewaytest.Gateways{}, func(t *testing.T, s *stage) {
			s.maker.Engine = deaf{s.Engine, func(engine.Owner) bool { return true }}
			if _, err := s.renew(t.Context(), denies("9.9.9.0/24")); err == nil || err.Error() != "the policy of r1: the engine did not answer in 30s" {
				t.Errorf("it says %v", err)
			}
		})
	})
	t.Run("after another failure", func(t *testing.T) {
		lead(t, &gatewaytest.Gateways{}, func(t *testing.T, s *stage) {
			s.begin(t, "one", "r1")
			s.Break(enginetest.Run, enginetest.Times(1, engine.ErrUnavailable))
			s.Break(enginetest.State, enginetest.Never())
			began := time.Now()
			// It is not known that a program began, so nothing is said of one.
			says := "the policy of r1: " + engine.ErrUnavailable.Error()
			if renewed, err := s.renew(t.Context(), denies("9.9.9.0/24")); renewed || err == nil || err.Error() != says || time.Since(began) != findTime {
				t.Errorf("after %s it is renewed %t, %v", time.Since(began), renewed, err)
			}
		})
	})
}

// TestAnInstanceThatIsReadInPart hides no failure when the gateway may be in the rest, and
// keeps nothing from one that is found.
func TestAnInstanceThatIsReadInPart(t *testing.T) {
	lead(t, &gatewaytest.Gateways{}, func(t *testing.T, s *stage) {
		s.maker.Engine = partly{s.Engine}
		if renewed, err := s.renew(t.Context(), denies("9.9.9.0/24")); renewed || !errors.Is(err, errPart) {
			t.Errorf("it is renewed %t, %v", renewed, err)
		}
		if _, err := s.maker.EndGateway(t.Context(), "one", "r1"); !errors.Is(err, errPart) {
			t.Errorf("its gateway is ended with %v", err)
		}
		job := s.begin(t, "one", "r1")
		if renewed, err := s.renew(t.Context(), denies("9.9.9.0/24")); err != nil || !renewed {
			t.Errorf("one that is there is renewed %t, %v", renewed, err)
		}
		if _, err := s.maker.EndGateway(t.Context(), "one", "r1"); err != nil {
			t.Errorf("one that is there is ended with %v", err)
		}
		job.goesOn(t)
	})
}

// TestAnAnswerAtTheEndOfItsTimeCounts: what was asked is done.
func TestAnAnswerAtTheEndOfItsTimeCounts(t *testing.T) {
	lead(t, &gatewaytest.Gateways{}, func(t *testing.T, s *stage) {
		job := s.begin(t, "one", "r1")
		s.maker.Engine = between{s.Engine, func() { <-time.After(findTime) }}
		if renewed, err := s.renew(t.Context(), denies("9.9.9.0/24")); err != nil || !renewed {
			t.Errorf("it is renewed %t, %v", renewed, err)
		}
		job.goesOn(t)
	})
}

// TestTheNextPolicyServesAfterOneThatIsNotKnown, as when its answer was lost.
func TestTheNextPolicyServesAfterOneThatIsNotKnown(t *testing.T) {
	g := &gatewaytest.Gateways{}
	lead(t, g, func(t *testing.T, s *stage) {
		job := s.begin(t, "one", "r1")
		s.Break(enginetest.Run, enginetest.Done(1, engine.ErrUnavailable))
		if renewed, err := s.renew(t.Context(), denies("9.9.9.0/24")); renewed || !errors.Is(err, engine.ErrUnavailable) {
			t.Errorf("with no answer it is renewed %t, %v", renewed, err)
		}
		s.holds(t, g, denies("9.9.9.0/24"))
		<-time.After(time.Second)
		if renewed, err := s.renew(t.Context(), denies("8.8.8.0/24")); err != nil || !renewed {
			t.Errorf("it is renewed %t, %v", renewed, err)
		}
		s.holds(t, g, denies("8.8.8.0/24"))
		job.goesOn(t)
	})
}

// TestNoPolicyComesOverALaterOne, though its program does: that of a call that nobody waits
// for any more, and that of one that was slower than the next.
func TestNoPolicyComesOverALaterOne(t *testing.T) {
	g := &gatewaytest.Gateways{Meets: first(gateway.ApplyTime)}
	lead(t, g, func(t *testing.T, s *stage) {
		job := s.begin(t, "one", "r1")
		ctx, leave := context.WithTimeout(t.Context(), time.Second)
		defer leave()
		if renewed, err := s.renew(ctx, denies("9.9.9.0/24")); renewed || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("with nobody that waits it is renewed %t, %v", renewed, err)
		}
		slow, over := s.maker, make(chan struct{})
		slow.Engine = between{s.Engine, func() { <-time.After(10 * time.Second) }}
		go func() {
			defer close(over)
			if renewed, err := slow.Renew(t.Context(), "one", "r1", s.job.Uplink, denies("7.7.7.0/24")); renewed || err == nil {
				t.Errorf("the slow one is renewed %t, %v", renewed, err)
			}
		}()
		<-time.After(time.Second)
		if renewed, err := s.renew(t.Context(), denies("8.8.8.0/24")); err != nil || !renewed {
			t.Errorf("the last one is renewed %t, %v", renewed, err)
		}
		<-over
		<-time.After(gateway.ApplyTime)
		s.holds(t, g, denies("8.8.8.0/24"))
		if _, old := g.Refused(); old != 2 {
			t.Errorf("%d older ones came", old)
		}
		job.goesOn(t)
	})
}

// TestALongPolicyArrivesWhole, also when it is longer than an argument of a program, and one
// that no gateway reads is not given.
func TestALongPolicyArrivesWhole(t *testing.T) {
	denied := func(count int) (reach egress.Reach) {
		reach = denies("9.9.9.0/24")
		for i := range count {
			reach.Denied = append(reach.Denied, netip.PrefixFrom(netip.AddrFrom4([4]byte{100, byte(i >> 16), byte(i >> 8), byte(i)}), 32))
		}
		return reach
	}
	g := &gatewaytest.Gateways{}
	lead(t, g, func(t *testing.T, s *stage) {
		job := s.begin(t, "one", "r1")
		if renewed, err := s.renew(t.Context(), denied(20_000)); err != nil || !renewed {
			t.Errorf("it is renewed %t, %v", renewed, err)
		}
		if got := s.policy(t, g, "one", "r1").Reach; !reflect.DeepEqual(got, denied(20_000)) {
			t.Errorf("%d ranges arrive", len(got.Denied))
		}
		if renewed, err := s.renew(t.Context(), denied(80_000)); renewed || err == nil || errors.Is(err, ErrOtherForm) || s.Calls(enginetest.Run) != 1 {
			t.Errorf("one that is too long is renewed %t, %v", renewed, err)
		}
		job.goesOn(t)
	})
}

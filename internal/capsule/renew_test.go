// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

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
		// Neither what is of another runner answers, nor what is of another kind. The rest takes
		// a second, and a policy is as old as the call that asks for it.
		s.maker.Engine = deaf{s.Engine, func(of engine.Owner) bool { <-time.After(time.Second); return ofAll(of) || of.Part == "" }}
		for _, reach := range []egress.Reach{denies("9.9.9.0/24"), denies("8.8.8.0/24")} {
			asked := time.Now().UnixNano()
			if renewed, err := s.renew(t.Context(), reach); err != nil || !renewed {
				t.Fatalf("it is renewed %t, %v", renewed, err)
			}
			want := gateway.Policy{Version: gateway.PolicyVersion, Asked: asked, Job: s.its(t, "one", "r1", engine.PartNetwork).Range, Uplink: s.job.Uplink.Range, Reach: reach}
			if got := s.policy(t, g, "one", "r1"); !reflect.DeepEqual(got, want) {
				t.Errorf("its gateway holds %+v, want %+v", got, want)
			}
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
		g    *gatewaytest.Gateways
		form bool
		says string
	}{
		"its kernel refuses":          {&gatewaytest.Gateways{Meets: ends(1, "no room\n")}, false, "the policy of r1: its program ended with 1: no room"},
		"it takes another form":       {&gatewaytest.Gateways{Meets: ends(protocol.OtherForm, "the form\n")}, true, ": its program ended with 80: the form"},
		"it said that it has another": {&gatewaytest.Gateways{Form: gateway.PolicyVersion + 1}, true, ": 2, and this controller gives 1"},
	} {
		t.Run(name, func(t *testing.T) {
			lead(t, c.g, func(t *testing.T, s *stage) {
				job := s.begin(t, "one", "r1")
				if renewed, err := s.renew(t.Context(), denies("9.9.9.0/24")); renewed || err == nil || !strings.HasSuffix(err.Error(), c.says) || errors.Is(err, ErrOtherForm) != c.form {
					t.Errorf("it is renewed %t, %v", renewed, err)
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
}

// TestARunnerWithNoGatewayThatRunsOwesNothing, whenever that one went.
func TestARunnerWithNoGatewayThatRunsOwesNothing(t *testing.T) {
	ends := func(t *testing.T, s *stage) {
		if err := s.Stop(t.Context(), s.its(t, "one", "r1", engine.PartGateway).ID); err != nil {
			t.Error(err)
		}
	}
	goes := func(t *testing.T, s *stage) {
		if err := s.Remove(t.Context(), s.its(t, "one", "r1", engine.PartGateway)); err != nil {
			t.Error(err)
		}
	}
	for name, when := range map[string]func(t *testing.T, s *stage){
		"it ended": ends,
		"it goes after the look": func(t *testing.T, s *stage) {
			s.maker.Engine = between{s.Engine, sync.OnceFunc(func() { goes(t, s) })}
		},
		"it ends while its program works": func(t *testing.T, s *stage) {
			time.AfterFunc(10*time.Second, func() { ends(t, s) })
		},
	} {
		t.Run(name, func(t *testing.T) {
			slow := func(context.Context, enginetest.Process, gateway.Policy) int { <-time.After(time.Minute); return 0 }
			lead(t, &gatewaytest.Gateways{Meets: slow}, func(t *testing.T, s *stage) {
				s.begin(t, "one", "r1")
				when(t, s)
				if renewed, err := s.renew(t.Context(), denies("9.9.9.0/24")); err != nil || renewed {
					t.Errorf("it is renewed %t, %v", renewed, err)
				}
			})
		})
	}
}

// between is an engine to which something happens once it said what there is.
type between struct {
	*enginetest.Engine
	then func()
}

func (e between) Owned(ctx context.Context, of engine.Owner) ([]engine.Object, error) {
	defer e.then()
	return e.Engine.Owned(ctx, of)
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
	for silent, want := range map[enginetest.Call]struct {
		long time.Duration
		says string
	}{
		enginetest.Owned:  {findTime, "the engine did not answer in 30s"},
		enginetest.Output: {findTime, "no word that the gateway is ready came in 30s"},
		enginetest.Run:    {renewTime, "its program did not answer in 1m30s"},
		enginetest.State:  {findTime, engine.ErrUnavailable.Error()}, // why it was asked
	} {
		t.Run(string(silent), func(t *testing.T) {
			lead(t, &gatewaytest.Gateways{}, func(t *testing.T, s *stage) {
				job := s.begin(t, "one", "r1")
				if silent == enginetest.State { // which is asked after a failure alone
					s.Break(enginetest.Run, enginetest.Times(1, engine.ErrUnavailable))
				}
				mend := s.Break(silent, enginetest.Never())
				began := time.Now()
				if renewed, err := s.renew(t.Context(), denies("9.9.9.0/24")); renewed || err == nil || !strings.HasSuffix(err.Error(), want.says) || time.Since(began) != want.long {
					t.Errorf("after %s it is renewed %t, %v", time.Since(began), renewed, err)
				}
				mend()
				job.goesOn(t)
			})
		})
	}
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

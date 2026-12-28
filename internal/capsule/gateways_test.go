// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/gateway/gatewaytest"
)

// lead puts a stage in a bubble whose gateways take another policy.
func lead(t *testing.T, g *gatewaytest.Gateways, body func(t *testing.T, s *stage)) {
	t.Helper()
	play(t, g.Program, nil, body)
}

// policy gives the one that the gateway of a runner holds.
func (s *stage) policy(t *testing.T, g *gatewaytest.Gateways, instance, runner string) gateway.Policy {
	t.Helper()
	return g.Of(s.its(t, instance, runner, engine.PartNetwork).Range)
}

// its is one thing of a runner.
func (s *stage) its(t *testing.T, instance, runner string, part engine.Part) engine.Object {
	t.Helper()
	for _, one := range s.Left() {
		if one.Owner == (engine.Owner{Instance: instance, Part: part, Runner: runner}) {
			return one
		}
	}
	t.Fatalf("the runner %s of %s has no %s", runner, instance, part)
	return engine.Object{}
}

// began is a job of 10 minutes that ends with 7.
type began struct {
	leaves context.CancelFunc           // its controller stops, and the job goes on
	ends   func() (engine.State, error) // waits for the end of that controller
}

// begin gives a job at its work.
func (s *stage) begin(t *testing.T, instance, runner string) began {
	t.Helper()
	job := s.job
	job.Instance, job.Runner = instance, runner
	var err error
	if job.Uplink, err = s.Uplink(t.Context(), instance); err != nil {
		t.Fatal(err)
	}
	ctx, leaves := context.WithCancel(t.Context())
	var state engine.State
	over := make(chan struct{})
	go func() {
		defer close(over)
		state, err = s.maker.Run(ctx, job, s.ask("7 after 10m"), s.tell())
	}()
	synctest.Wait()
	return began{leaves, func() (engine.State, error) { <-over; return state, err }}
}

// goesOn holds a job to its own end, which is with 7.
func (b began) goesOn(t *testing.T) {
	t.Helper()
	if state, err := b.ends(); err != nil || state.Code != 7 {
		t.Errorf("the job ended with %d, %v", state.Code, err)
	}
	b.leaves()
}

// TestOneGatewayIsEndedAndNoOther, at once though it does not hear, and its job goes on.
func TestOneGatewayIsEndedAndNoOther(t *testing.T) {
	lead(t, &gatewaytest.Gateways{}, func(t *testing.T, s *stage) {
		jobs := []began{s.begin(t, "one", "r1"), s.begin(t, "one", "r2"), s.begin(t, "two", "r1")}
		began := time.Now()
		for _, one := range []struct {
			runner string
			ends   bool
		}{{"r1", true}, {"r1", false}, {"", false}} {
			if ended, err := s.maker.EndGateway(t.Context(), "one", one.runner); err != nil || ended != one.ends {
				t.Errorf("of the runner %q it says %t, %v", one.runner, ended, err)
			}
		}
		if long := time.Since(began); long != 0 {
			t.Errorf("it took %s", long)
		}
		s.its(t, "one", "r2", engine.PartGateway)
		s.its(t, "two", "r1", engine.PartGateway)
		for _, job := range jobs {
			job.goesOn(t)
		}
		s.Break(enginetest.Remove, enginetest.Never())
		began = time.Now()
		if ended, err := s.maker.EndGateway(t.Context(), "one", "r2"); ended || err == nil || time.Since(began) != findTime {
			t.Errorf("with no answer of the engine it says %t, %v after %s", ended, err, time.Since(began))
		}
	})
}

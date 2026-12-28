// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"context"
	"reflect"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/egress"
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

// first has the first of the later policies take some time to come to its gateway, and no other.
func first(long time.Duration) func(context.Context, enginetest.Process, gateway.Policy) int {
	var came atomic.Bool
	return func(context.Context, enginetest.Process, gateway.Policy) int {
		if !came.Swap(true) {
			<-time.After(long)
		}
		return 0
	}
}

// policy gives the one that the gateway of a runner holds.
func (s *stage) policy(t *testing.T, g *gatewaytest.Gateways, instance, runner string) gateway.Policy {
	t.Helper()
	return g.Of(s.its(t, instance, runner, engine.PartNetwork).Range)
}

// holds holds the gateway of the runner r1 of the instance "one" to a reach.
func (s *stage) holds(t *testing.T, g *gatewaytest.Gateways, want egress.Reach) {
	t.Helper()
	if got := s.policy(t, g, "one", "r1").Reach; !reflect.DeepEqual(got, want) {
		t.Errorf("its gateway holds %+v, want %+v", got, want)
	}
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

// between is an engine to which something happens once it said what there is.
type between struct {
	*enginetest.Engine
	then func()
}

func (e between) Owned(ctx context.Context, of engine.Owner) ([]engine.Object, error) {
	defer e.then()
	return e.Engine.Owned(ctx, of)
}

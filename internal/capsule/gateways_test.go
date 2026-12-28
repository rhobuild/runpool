// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"bufio"
	"context"
	"net/netip"
	"reflect"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// gateways are those of a stage, whose jobs may be given another policy.
type gateways struct {
	form     int                // the one that they say
	installs time.Duration      // from the first policy of a gateway to its word
	instead  enginetest.Program // of the one that gives another policy

	mu    sync.Mutex
	works []time.Duration                 // how long each of those programs takes, and the others nothing
	holds map[netip.Prefix]gateway.Policy // what each kernel holds, by the network of the job
	early int                             // the policies that came before the first one was in force
	old   int                             // and those that were older than the one in force
}

// lead puts a stage in a bubble whose gateways take another policy.
func lead(t *testing.T, g *gateways, body func(t *testing.T, s *stage)) {
	t.Helper()
	g.holds = map[netip.Prefix]gateway.Policy{}
	if g.form == 0 {
		g.form = gateway.PolicyVersion
	}
	play(t, g.program, nil, body)
}

// program is that of the image of a gateway.
func (g *gateways) program(ctx context.Context, p enginetest.Process) int {
	if slices.Equal(p.Arguments, []string{"policy"}) {
		if g.instead != nil {
			return g.instead(ctx, p)
		}
		return g.another(p)
	}
	line, err := bufio.NewReader(p.In).ReadBytes('\n')
	if err != nil {
		return 1
	}
	first, err := gateway.DecodePolicy(line)
	if err != nil {
		return protocol.OtherForm
	}
	if protocol.Say(p.Out, protocol.Word{Word: "of a later gateway"}) != nil { // which is not that it is ready
		return 1
	}
	select {
	case <-time.After(g.installs):
	case <-ctx.Done():
		return 0
	}
	g.mu.Lock()
	g.holds[first.Job] = first
	g.mu.Unlock()
	if protocol.Say(p.Out, protocol.Word{Word: protocol.Ready, Policy: g.form}) != nil {
		return 1
	}
	<-ctx.Done() // It does not hear the word to end.
	return 0
}

// another takes a policy as the program for it does, which goes on when nobody waits.
func (g *gateways) another(p enginetest.Process) int {
	line, err := bufio.NewReader(p.In).ReadBytes('\n')
	if err != nil {
		return 1
	}
	next, err := gateway.DecodePolicy(line)
	if err != nil {
		return protocol.OtherForm
	}
	g.mu.Lock()
	var long time.Duration
	if len(g.works) > 0 {
		long, g.works = g.works[0], g.works[1:]
	}
	g.mu.Unlock()
	<-time.After(long)
	g.mu.Lock()
	defer g.mu.Unlock()
	switch held, there := g.holds[next.Job]; {
	case !there:
		g.early++
		return 1
	case next.Asked <= held.Asked:
		g.old++
		return 1
	}
	g.holds[next.Job] = next
	return 0
}

// of gives the policy that the gateway of a runner holds.
func (g *gateways) of(t *testing.T, s *stage, instance, runner string) gateway.Policy {
	t.Helper()
	network := s.its(t, instance, runner, engine.PartNetwork).Range
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.holds[network]
}

// holdsReach holds the gateway of the runner r1 of the instance "one" to a reach.
func (g *gateways) holdsReach(t *testing.T, s *stage, want egress.Reach) {
	t.Helper()
	if got := g.of(t, s, "one", "r1").Reach; !reflect.DeepEqual(got, want) {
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

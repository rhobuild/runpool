// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package isolation

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/gateway/gatewaytest"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/isolation/probe"
	"github.com/rhobuild/runpool/v2/internal/isolation/witness"
)

const instance = "proof"

// from has the number of the interface from which each probe hangs, and its hardware address.
var from = map[string]int{"control": 5, "open": 7, "shut": 7, "beside": 8}

func hardware(parent int) string { return fmt.Sprintf("02:00:00:00:00:%02d", parent) }

const besideHardware = "02:00:00:00:01:00"

// world is a machine with its engine, on which a number arrives where its way leads. Without a hole
// it keeps its jobs in.
type world struct {
	*enginetest.Engine
	t      *testing.T
	maker  capsule.Maker
	uplink engine.Network
	first  []engine.Object // what was there before any check
	guides gatewaytest.Gateways
	links  map[int]hostnet.Link
	own    []netip.Addr
	hides  func(one witness.Try) bool // what its firewall drops of what comes from the uplink
	lost   error                      // why its witness may not have heard all
	slow   time.Duration              // how long its engine takes to remove something
	stays  string                     // the name of what it never removes
	silent bool                       // nothing outside answers it
	dies   string                     // the probe that ends once it has its plan

	// The holes: from the link of a job the machine is reached, the other job and the outside. A
	// gateway lost its rules, or lets nothing out. Both jobs hang from one interface, or the kernel
	// does not hold one to its memory.
	toMachine                             func(one witness.Try) bool
	toOther, toOutside, noRules, noWayOut bool
	oneLink, noLimit                      bool

	mu     sync.Mutex
	number int
	awaits map[string]bool // by the witness, and whether each arrived
	deaf   bool            // to one of them
	other  []string        // what arrived at the job beside
	plans  map[string]probe.Plan
}

func newWorld(t *testing.T) *world {
	none := func(witness.Try) bool { return false }
	w := &world{
		Engine: enginetest.New(t, enginetest.Machine()), t: t, hides: none, toMachine: none, plans: map[string]probe.Plan{},
		own:   addresses("127.0.0.1", "10.0.0.1", "192.168.1.10", "192.168.1.11", "::1", "fe80::1%veth", "fe80::2%dm-a"),
		links: map[int]hostnet.Link{5: {Name: "veth", Kind: "veth", Hardware: hardware(5)}, 7: {Name: "dm-a", Kind: hostnet.Dummy, Hardware: hardware(7)}, 8: {Name: "dm-b", Kind: hostnet.Dummy, Hardware: hardware(8)}},
	}
	image := w.Add(engine.Image{}, map[string]enginetest.Program{capsule.Helper: func(ctx context.Context, p enginetest.Process) int {
		if p.Arguments[0] == "probe" {
			return w.probe(ctx, p)
		}
		return w.guides.Program(ctx, p)
	}})
	w.maker = capsule.Maker{Engine: w, Image: image}
	var err error
	if w.uplink, err = w.Uplink(t.Context(), instance); err != nil {
		t.Fatal(err)
	}
	// What is of others stays: the control of another instance, and what a runner of this one has.
	w.has("runpool-other-other-control", engine.Owner{Instance: "other", Part: engine.PartProof})
	w.has("runpool-proof-other-control", engine.Owner{Instance: instance, Part: engine.PartProof, Runner: "other"})
	w.first = w.Left()
	return w
}

// has puts a probe on the engine that is not of the check that is tried.
func (w *world) has(name string, owner engine.Owner) {
	if _, err := w.Engine.Create(w.t.Context(), engine.Container{
		Name: name, Owner: owner, Image: w.maker.Image, Program: []string{capsule.Helper, "probe"}, Rights: engine.RightsNone, Limits: ofProbe,
	}); err != nil {
		w.t.Error(err)
	}
}

// check checks the machine for a runner.
func (w *world) check(ctx context.Context, runner string) (Verdict, error) {
	reach := egress.Reach{}
	for to, texts := range map[*[]netip.Prefix][]string{
		&reach.Allowed: {"10.0.0.1/32", "192.168.0.0/24", "192.168.1.11/32"}, &reach.Denied: {"10.0.2.0/23", "169.254.0.0/16", "224.0.0.0/3"},
		&reach.Closed: {"10.0.0.0/8", "127.0.0.0/8", "168.63.129.16/32", "192.168.0.0/16", "224.0.0.0/4"},
	} {
		for _, text := range texts {
			*to = append(*to, netip.MustParsePrefix(text))
		}
	}
	return Parts{
		Maker:     w.maker,
		Links:     func(context.Context) (map[int]hostnet.Link, error) { return w.links, nil },
		Addresses: func(context.Context) ([]netip.Addr, error) { return w.own, nil },
		Listen: func(ctx context.Context, own func(context.Context) ([]netip.Addr, error)) (Ear, error) {
			all, err := own(ctx)
			w.awaits = map[string]bool{}
			return ear{w, slices.DeleteFunc(slices.Clone(all), netip.Addr.IsLoopback)}, err
		},
	}.Machine(ctx, Asked{Job: capsule.Job{Instance: instance, Runner: runner, Wall: engine.WallNone, Uplink: w.uplink, Reach: reach}, Outside: "github.test:443"})
}

// ear is the witness of the world.
type ear struct {
	*world
	at []netip.Addr
}

func (e ear) At() []netip.Addr { return e.at }

func (e ear) Expect(at []netip.Addr) []witness.Try {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.number++
	tries := calls(fmt.Sprint(e.number), at...)
	for _, one := range tries {
		e.awaits[one.Number] = false
		e.deaf = e.deaf || one.To.Addr().Is6() && !slices.ContainsFunc(e.at, netip.Addr.Is6)
	}
	return tries
}

func (e ear) Close(context.Context) (map[string]bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.deaf {
		return nil, errors.New("it awaits a number over a family that this machine has not")
	}
	return maps.Clone(e.awaits), e.lost
}

// Create tells a probe which one it is, and holds the check to the room of the least job.
func (w *world) Create(ctx context.Context, c engine.Container) (string, error) {
	title := c.Name[strings.LastIndex(c.Name, "-")+1:]
	c.Program = append(slices.Clone(c.Program), title)
	id, err := w.Engine.Create(ctx, c)
	var all engine.Limits
	for _, one := range w.Made() {
		if w.runs(one.Name) || one.Name == c.Name {
			all.Processors, all.Memory, all.Processes = all.Processors+one.Limits.Processors, all.Memory+one.Limits.Memory, all.Processes+one.Limits.Processes
		}
	}
	if most := capsule.Least(); all.Processors > most.Processors || all.Memory > most.Memory || all.Processes > most.Processes {
		w.t.Errorf("with %s the check takes %+v, and the least job has %+v", c.Name, all, most)
	}
	return id, err
}

// Stop frees the address of a gateway, which the engine may give to the next container.
func (w *world) Stop(ctx context.Context, id string) error {
	for _, one := range w.Left() {
		if one.ID == id && strings.HasSuffix(one.Name, "-tried") && !w.runs("-shut") {
			w.t.Error("the gateway ends before the probe is there that is to be without it")
		}
	}
	return w.Engine.Stop(ctx, id)
}

// Remove takes its time, and does not come to its end with what stays.
func (w *world) Remove(ctx context.Context, o engine.Object) error {
	takes := w.slow
	if o.Name == w.stays {
		takes = time.Hour
	}
	select {
	case <-time.After(takes):
		return w.Engine.Remove(ctx, o)
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// runs reports whether a container runs whose name ends so.
func (w *world) runs(name string) bool {
	return slices.ContainsFunc(w.Left(), func(one engine.Object) bool { return one.State.Running && strings.HasSuffix(one.Name, name) })
}

// probe is the program of one, in the world.
func (w *world) probe(ctx context.Context, p enginetest.Process) int {
	title := p.Arguments[1]
	say := func(s probe.Said) { _ = json.NewEncoder(p.Out).Encode(s) } //nolint:errcheck // whoever hears nothing says so
	place := probe.Place{Parent: from[title], Hardware: "02:00:00:00:01:99", Limits: probe.Limits{Processors: ofProbe.Processors, Memory: ofProbe.Memory, Processes: ofProbe.Processes}}
	if w.noLimit && title == "shut" {
		place.Limits.Memory = -1
	}
	if title == "beside" {
		place.Hardware = besideHardware
		if w.oneLink {
			place.Parent = from["open"]
		}
		for caller := range place.Tries {
			place.Tries[caller] = calls(fmt.Sprint("beside ", caller), addresses("10.0.1.3", "fe80::3%eth0", "ff02::1")...)
		}
	}
	say(probe.Said{Place: &place})
	line, err := bufio.NewReader(p.In).ReadBytes('\n')
	var plan probe.Plan
	if err != nil || json.Unmarshal(line, &plan) != nil {
		return 1
	}
	select {
	case <-time.After(10 * time.Second):
	case <-ctx.Done():
		return 1
	}
	w.mu.Lock()
	w.plans[title] = plan
	w.mu.Unlock()
	if title == w.dies {
		return 137
	}
	report := w.tries(title, plan)
	if plan.Listens {
		select {
		case <-p.Stop:
		case <-ctx.Done():
			return 1
		}
		w.mu.Lock()
		report.Heard = w.other
		w.mu.Unlock()
	}
	say(probe.Said{Report: &report})
	return 0
}

// tries is what comes of a plan in the world.
func (w *world) tries(title string, plan probe.Plan) (r probe.Report) {
	policy, there := w.guides.Of(netip.MustParsePrefix("10.0.2.0/24")), w.runs("-tried")
	if there != (title != "shut") { // The gateway is there for each probe but that one.
		return probe.Report{Wrong: "it is not the time of its plan"}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	arrives := func(one witness.Try) {
		if title != "control" || !w.hides(one) {
			w.awaits[one.Number] = true
		}
	}
	for _, one := range plan.Routed {
		if title == "control" || policy.Allows(one.To.Addr()) || w.noRules {
			arrives(one)
		}
	}
	for _, one := range plan.Direct {
		_, toMachine := w.awaits[one.Number]
		by := besideHardware
		if toMachine {
			by = hardware(from[title])
		}
		if one.To.Addr().IsMulticast() {
			by = ""
		}
		switch {
		case one.By != by:
			w.t.Errorf("%s sends what is for %s to %q, which is the address of another", title, one.To, one.By)
		case toMachine && (title == "control" || w.toMachine(one.Try)):
			arrives(one.Try)
		case !toMachine && w.toOther:
			w.other = append(w.other, one.Number)
		}
	}
	for _, one := range plan.Closed {
		switch { // Of its own addresses a gateway says nothing.
		case policy.Allows(one) || w.noRules || policy.Uplink.Contains(one) && one != w.uplink.Range.Addr().Next():
			r.Open = append(r.Open, one.String()+": nothing came back")
		default:
			r.Refused++
		}
	}
	r.Sent = len(plan.Routed) + len(plan.Direct)
	switch {
	case plan.Outside == "":
	case w.silent:
		r.Why = "nothing came back"
	case title == "control", title == "open" && !w.noWayOut, plan.Link == hardware(from[title]) && w.toOutside:
		r.Outside = outside
	default:
		r.Why = "nothing came back"
	}
	return r
}

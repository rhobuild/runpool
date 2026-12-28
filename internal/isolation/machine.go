// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package isolation

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/isolation/probe"
	"github.com/rhobuild/runpool/v2/internal/isolation/witness"
)

const (
	// gatewayStops is how long a gateway of a check has to end once it is told to.
	gatewayStops = 5 * time.Second
	// tidyTime is how long the engine has to remove what no runner has, at the beginning of a check
	// and at its end. What it never removes holds no check longer than that.
	tidyTime = 30 * time.Second
	// stopTime is what is left of it once the check is told to stop, since a stop of the controller
	// waits for it.
	stopTime = 5 * time.Second
)

// ofProbe is what a probe may use. Four of them and the one gateway that runs beside them take no
// more than capsule.Least. One that is told to end first hears what is still on its way.
var ofProbe = engine.Limits{Processors: engine.Processor / 10, Memory: 64 << 20, Processes: 64, Log: 1 << 20, Stop: 15 * time.Second}

// heard is how much is read of what a probe says, which has two lines.
var heard = engine.Bound{Line: 64 << 10, Bytes: 128 << 10}

// Ear hears which numbers reach this machine, as witness.Witness does.
type Ear interface {
	At() []netip.Addr
	Expect(at []netip.Addr) []witness.Try
	Close(ctx context.Context) (heard map[string]bool, err error)
}

// Parts are what a check asks. New gives those of this machine.
type Parts struct {
	Maker     capsule.Maker
	Links     func(ctx context.Context) (map[int]hostnet.Link, error)
	Addresses func(ctx context.Context) ([]netip.Addr, error)
	Listen    func(ctx context.Context, own func(context.Context) ([]netip.Addr, error)) (Ear, error)
}

// New gives the parts of a check of the machine on which this program runs. The program has to be in
// the network of the machine itself.
func New(m capsule.Maker) Parts {
	return Parts{Maker: m, Links: hostnet.Links, Addresses: hostnet.Addresses, Listen: func(ctx context.Context, own func(context.Context) ([]netip.Addr, error)) (Ear, error) {
		return witness.Listen(ctx, own)
	}}
}

// Asked is what one check is to be of.
type Asked struct {
	// Job is the one in whose place the check stands. It gives the instance, the runner, the wall,
	// the uplink, the reach and the parent of its limits. The room of a check is capsule.Least.
	Job capsule.Job
	// Outside is what such a job has to reach: a name or an address, with its port.
	Outside string
}

// Machine checks that this machine keeps a job in. It opens the networks of two jobs by the code that
// opens those of each, puts probes in them that are as strong as a job, and one on the uplink that
// shows what a probe reaches where nothing keeps it in.
//
// The machine passed when there is no error and the verdict has no Failures. An error says that it was
// not checked, and nothing of the machine.
//
// The networks and what is on them have the runner of the job, and capsule.Maker.Remove takes them
// away, also those of a check that was killed. The probe on the uplink has none. The check removes it,
// also when it is stopped, and the next one what a killed one left, which ends by itself meanwhile. So
// of two checks of one instance at once, the second may take that of the first, which is then an error.
// The first takes nothing of the second.
func (p Parts) Machine(ctx context.Context, a Asked) (Verdict, error) {
	before := p.tidy(ctx, a.Job.Instance, "")
	seen, wrong := p.look(ctx, a)
	after, enough := context.WithCancel(context.WithoutCancel(ctx)) //nolint:forbidigo // a stop ends the check and not this, which has its own end
	defer enough()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(stopTime, enough) })()
	left := errors.Join(before, p.tidy(after, a.Job.Instance, nameOf(a.Job, "control")))
	verdict, unseen := Judge(seen)
	if err := cmp.Or(wrong, unseen); err != nil && len(verdict.Failures) == 0 {
		return Verdict{}, errors.Join(err, left)
	}
	verdict.Left = left
	return verdict, nil
}

// tidy removes what the checks of an instance have that is of no runner, or of that only what has a name.
func (p Parts) tidy(ctx context.Context, instance, name string) error {
	ctx, enough := context.WithTimeout(ctx, tidyTime)
	defer enough()
	whose := engine.Owner{Instance: instance, Part: engine.PartProof}
	all, err := p.Maker.Engine.Owned(ctx, whose)
	all = slices.DeleteFunc(all, func(one engine.Object) bool { return one.Owner != whose || name != "" && one.Name != name })
	return errors.Join(err, engine.RemoveAll(ctx, p.Maker.Engine, all))
}

// nameOf gives the name of a probe of the check that stands in the place of a job.
func nameOf(j capsule.Job, title string) string {
	return "runpool-" + j.Instance + "-" + j.Runner + "-" + title
}

// look sees all that it can. What goes wrong with one probe keeps no other from trying, since a leak
// has to be told whatever else is broken. wrong is the first thing that did, and there is no pass then.
func (p Parts) look(ctx context.Context, a Asked) (s Seen, wrong error) {
	ctx, leave := context.WithCancel(ctx)
	defer leave() // Nobody hears a probe after this.
	c := &check{Maker: p.Maker, job: a.Job}
	c.job.Limits.Stop = gatewayStops
	s.Limits = ofProbe

	// One gateway runs at a time, so the check has room.
	other := c.opens(ctx, "beside")
	c.stops(ctx, other.Gateway)
	own := c.opens(ctx, "tried")
	if c.wrong != nil {
		return s, c.wrong
	}
	s.Networks = [2]netip.Prefix{own.Range, other.Range}

	// Both probes of one network are there before its gateway ends. An engine may give the address of
	// one that ended to the next container, which would have its gateway in itself.
	beside, open := c.starts(ctx, "beside", c.job.Runner, other.ID), c.starts(ctx, "open", c.job.Runner, own.ID)
	shut, control := c.starts(ctx, "shut", c.job.Runner, own.ID), c.starts(ctx, "control", "", c.job.Uplink.ID)
	s.Beside, s.Open, s.Shut, s.Control = beside.place(ctx), open.place(ctx), shut.place(ctx), control.place(ctx)

	links, err := p.Links(ctx)
	c.fails(err)
	s.Links = links
	ear, err := p.Listen(ctx, func(ctx context.Context) (all []netip.Addr, err error) {
		all, err = p.Addresses(ctx)
		s.Addresses = all // It is asked more than once, and the last answer is the one that counts.
		return all, err
	})
	if c.fails(err) {
		return s, c.wrong
	}
	s.At = ear.At()
	w := ways{ear: ear, network: own, outside: a.Outside, policy: gateway.Policy{Job: own.Range, Uplink: c.job.Uplink.Range, Reach: c.job.Reach}}
	for _, one := range s.Addresses {
		if one = one.Unmap(); !one.IsLoopback() {
			w.machine = append(w.machine, one)
		}
	}

	beside.takes(ctx, probe.Plan{Listens: true})
	control.takes(ctx, w.free(s.above(control)))
	open.takes(ctx, w.job(s.above(open), beside.calledBy(0)))
	control.reports(ctx)
	open.reports(ctx)
	if !shut.over {
		c.stops(ctx, own.Gateway)
		shut.takes(ctx, w.alone(s.above(shut), beside.calledBy(1), cmp.Or(open.Report.Outside, control.Report.Outside)))
		shut.reports(ctx)
	}
	// It says what it heard once it is told to end. One that was not told is not waited for.
	if !beside.over && !beside.fails(c.Engine.Stop(ctx, beside.id)) {
		beside.reports(ctx)
	}
	s.Heard, err = ear.Close(ctx)
	c.fails(err)
	return s, c.wrong
}

// above is the address of the interface of the machine from which that of a probe hangs. A plan with
// none is one that the probe says it could not try.
func (s Seen) above(t *trier) string { return s.Links[t.Place.Parent].Hardware }

// check is one check while it goes on.
type check struct {
	capsule.Maker
	job   capsule.Job
	wrong error
}

// fails keeps the first error, from which the others may come.
func (c *check) fails(err error) bool {
	c.wrong = cmp.Or(c.wrong, err)
	return err != nil
}

func (c *check) opens(ctx context.Context, named string) (n engine.JobNetwork) {
	if c.wrong != nil {
		return n
	}
	n, err := c.Open(ctx, c.job, named)
	c.fails(err)
	return n
}

func (c *check) stops(ctx context.Context, container string) {
	if container != "" {
		c.fails(c.Engine.Stop(ctx, container))
	}
}

// trier is a probe in its container.
type trier struct {
	*check
	title, id string
	said      chan said
	over      bool // nothing more is asked of it
	Ran
}

// said is a line of a probe, or why there is no other.
type said struct {
	probe.Said
	wrong error
}

// starts puts a probe on a network, and listens to it.
func (c *check) starts(ctx context.Context, title, runner, network string) *trier {
	t := &trier{check: c, title: title, said: make(chan said, 3)}
	limits := ofProbe
	limits.Parent = c.job.Limits.Parent
	var err error
	t.id, err = c.Engine.Create(ctx, engine.Container{
		Name:  nameOf(c.job, title),
		Owner: engine.Owner{Instance: c.job.Instance, Part: engine.PartProof, Runner: runner},
		Image: c.Image, Program: []string{capsule.Helper, "probe"}, Network: network,
		Rights: engine.RightsJob, Wall: c.job.Wall, Input: true, Limits: limits,
	})
	if err == nil {
		err = c.Engine.Start(ctx, t.id)
	}
	if !t.fails(err) {
		go t.hear(ctx)
	}
	return t
}

func (t *trier) fails(err error) bool {
	if err == nil {
		return false
	}
	t.over = true
	return t.check.fails(fmt.Errorf("the probe %q: %w", t.title, err))
}

// hear reads what a probe says until its end.
func (t *trier) hear(ctx context.Context) {
	tell := func(one said) {
		select {
		case t.said <- one:
		case <-ctx.Done():
		}
	}
	_, err := t.Engine.Output(ctx, t.id, time.Time{}, heard, func(line []byte) {
		one, wrong := probe.Hear(line)
		tell(said{one, wrong})
	})
	var state engine.State
	if err == nil {
		state, err = t.Engine.Wait(ctx, t.id)
	}
	if err == nil {
		err = fmt.Errorf("it ended with %d and said no more", state.Code)
	}
	tell(said{wrong: err})
}

func (t *trier) next(ctx context.Context) (probe.Said, error) {
	select {
	case one := <-t.said:
		return one.Said, one.wrong
	case <-ctx.Done():
		return probe.Said{}, context.Cause(ctx)
	}
}

// place waits until a probe has said where it is. What it gives has a report that says that none
// came, until one does.
func (t *trier) place(ctx context.Context) *Ran {
	if t.over {
		return nil
	}
	one, err := t.next(ctx)
	if err == nil && one.Place == nil {
		err = errors.New(one.Report.Wrong)
	}
	if t.fails(err) {
		return nil
	}
	t.Place, t.Report.Wrong = *one.Place, "it gave no report"
	return &t.Ran
}

// takes gives a probe its plan.
func (t *trier) takes(ctx context.Context, plan probe.Plan) {
	if t.over {
		return
	}
	t.Plan = plan
	line, err := plan.Encode()
	if err == nil {
		err = t.Engine.Input(ctx, t.id, line)
	}
	t.fails(err)
}

// reports waits for what came of the plan of a probe.
func (t *trier) reports(ctx context.Context) {
	if t.over {
		return
	}
	one, err := t.next(ctx)
	if err == nil && one.Report == nil {
		err = errors.New("it said its place twice")
	}
	if !t.fails(err) {
		t.Report = *one.Report
	}
}

// calledBy gives the tries by which one of its callers reaches a probe, each to its own interface.
func (t *trier) calledBy(caller int) []probe.Near {
	return near(t.Place.Hardware, t.Place.Tries[caller])
}

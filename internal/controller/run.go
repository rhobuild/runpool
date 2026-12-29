// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller/account"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// cutting is how long what a disk may hold still has once a stop came, or its time was over.
const cutting = 5 * time.Second

// controller is one that has its store. Its parts know each other through it, since two of them may
// each need the other: an image is checked by a runner, and a runner begins in an image.
type controller struct {
	Parts           // whose log is the one of beats
	store           *state.Store
	facts           engine.Facts
	beats           *beats
	accounts        *account.Accounts
	admission       *admission
	disks           *disks
	networks        *networks
	jobs            *jobs
	machine         Machine
	pool            *runners.Pool
	images          *runnerimage.Keeper
	servings        *servings
	sets            *scalesets.Keeper
	inside, outside phase

	imaged chan struct{} // some profile has an image that had none, or the other way
	unseen trouble       // the machine failed its last check, and cannot be checked again
	other  chan error    // is given once that the engine is another one

	halt   chan struct{} // is closed for the pool to leave the runners
	pooled chan struct{} // is closed once it has, and then
	lost   error         // says why, when nobody asked it to
}

// phase is a part of the work that ends as one.
type phase struct {
	ctx     context.Context
	end     context.CancelFunc
	running sync.WaitGroup
}

func (p *phase) begin(ctx context.Context) { p.ctx, p.end = context.WithCancel(ctx) }

// Run serves the configuration until stop is closed, and then leaves in order: the jobs that run go
// on, and the next controller takes them up. It gives nothing then, and an error when it cannot begin
// or go on, as with an engine that does not answer or that became another one.
//
// When ctx ends before that everything stays as a kill leaves it. So it does when something here
// stands still, and when a stop comes while the disk hangs at the open of the state. The process is
// to end then with what this gives: what hangs may never come back, so nothing is waited for.
func Run(ctx context.Context, stop <-chan struct{}, p Parts) error {
	ctx, leave := context.WithCancel(ctx)
	defer leave()
	ended, stands := make(chan error, 1), make(chan error, 1)
	go func() { ended <- serve(ctx, stop, p, stands) }()
	select {
	case err := <-ended:
		return err
	case err := <-stands:
		return err
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// serve is Run for who may wait. Stands is given what the watch finds, which goes on until the store
// is closed: a disk that hangs holds that too.
func serve(ctx context.Context, stop <-chan struct{}, p Parts, stands chan<- error) error {
	starting, begun := until(ctx, stop)
	defer begun()
	store, err := Within(starting, p.Open)
	if err != nil {
		p.Engine.Close()
		return unless(stop, fmt.Errorf("open the state: %w", err))
	}
	c := &controller{Parts: p, store: store, beats: newBeats(store, p.Log),
		imaged: make(chan struct{}, 1), other: make(chan error, 1), halt: make(chan struct{}), pooled: make(chan struct{})}
	c.Log = c.beats.log
	watched, seen := context.WithCancel(ctx)
	defer seen()
	go func() {
		if err := c.beats.Watch(watched); err != nil {
			stands <- err
		}
	}()
	start := c.beats.begins("", "the start")
	c.accounts = account.New(p.File.Credentials, "controller", p.Via, c.Log)
	c.inside.begin(ctx)
	c.outside.begin(ctx)
	defer c.close()
	if err := c.prepare(starting); err != nil {
		return unless(stop, err)
	}
	c.begin()
	start.ends()
	begun()
	var why error
	select {
	case <-stop:
	case <-c.pooled:
		why = c.lost
	case why = <-c.other:
	case <-ctx.Done():
	}
	if why != nil { // It is said before the stop, since that may hang too.
		c.Log.Error("this controller cannot go on, and leaves in order", "error", why)
	}
	c.beats.begins("", "the stop") // The end of the watch is that of it.
	c.leave(ctx)
	return cmp.Or(why, c.lost)
}

// Within gives what do does. A disk that hangs holds that whatever ctx says, so what does not end soon after
// ctx is left to the end of the process, and the answer is then why ctx ended. It is for what leaves nothing
// to put in order: at the open of the state nothing has begun yet, and whoever only looks begins nothing.
func Within[T any](ctx context.Context, do func(ctx context.Context) (T, error)) (T, error) {
	type ended struct {
		gives T
		err   error
	}
	came := make(chan ended, 1)
	go func() {
		gives, err := do(ctx)
		came <- ended{gives, err}
	}()
	select {
	case one := <-came:
		return one.gives, one.err
	case <-ctx.Done():
	}
	select {
	case one := <-came:
		return one.gives, one.err
	case <-time.After(cutting):
		var nothing T
		return nothing, context.Cause(ctx)
	}
}

// until gives a context that ends with a stop too. A start has nothing to leave in order.
func until(ctx context.Context, stop <-chan struct{}) (context.Context, context.CancelFunc) {
	ctx, end := context.WithCancel(ctx)
	go func() {
		select {
		case <-stop:
			end()
		case <-ctx.Done():
		}
	}()
	return ctx, end
}

// unless gives the error of a start, or nothing when a stop came: that may be what cut it.
func unless(stop <-chan struct{}, err error) error {
	select {
	case <-stop:
		return nil
	default:
		return err
	}
}

// prepare makes the parts, on what the engine says and what the last controller left. Nothing begins
// that a start which is refused would leave behind.
func (c *controller) prepare(ctx context.Context) error {
	f := c.File
	if len(c.Files) != len(f.Profiles) {
		return fmt.Errorf("the files of %d profiles were read, and there are %d", len(c.Files), len(f.Profiles))
	}
	if c.Check == nil {
		return errors.New("nothing checks that this machine keeps a job in")
	}
	// From here on the state tells what is of this controller from what the last one left there. One that
	// was refused the instance, as on a copy of the folder, says nothing.
	if err := c.store.Update(ctx, (*state.Tx).RecordControllerStarted); err != nil {
		return fmt.Errorf("write down that this controller began: %w", err)
	}
	self, whole, noSwap, err := c.meet(ctx)
	if err != nil {
		return err
	}
	instance, maker := c.store.Instance(), capsule.Maker{Engine: c.Engine, Image: self.Image.ID, Files: c.Root, Architecture: c.facts.Architecture}
	c.admission = newAdmission(c.store, func(open bool) { c.pool.Admit(open) }, c.Log)
	c.disks = newDisks(c.Folder, f.Reserve.FreeDisk, c.store, c.admission, c.Log)
	c.disks.measure, c.disks.passed = c.Disks, c.beats.begins(state.LoopDisk, "the look at the disks").passed
	c.networks = newNetworks(c.Engine, maker, f.Network, f.Profiles, c.store, c.admission, c.Log)
	c.networks.machine, c.networks.heard, c.networks.passed = c.Networks, c.News, c.beats.begins("", "the look at the networks").passed
	c.jobs = newJobs(jobParts{Store: c.store, Engine: c.Engine, Instance: instance, Isolation: f.Isolation, Profiles: f.Profiles, Files: c.Files,
		Image: c.find, Reach: c.networks.Reach})
	c.machine = Machine{Maker: maker, Instance: instance, Job: c.jobs.For}
	c.images = c.imagesOf(f.Profiles)
	c.admission.mended, c.networks.begun = c.images.Mended, c.images.Begun
	book := Book{Store: c.store, Image: c.image}
	c.pool = runners.NewPool(runners.Shared{
		Book: book, Machine: c.machine, Whole: whole, Swap: noSwap,
		Reserve:  runners.Resources{NanoCPUs: int64(f.Reserve.CPU), MemoryBytes: int64(f.Reserve.Memory), SwapBytes: int64(f.Reserve.Swap)},
		Instance: instance, Passes: c.beats.counts, Log: c.Log,
	})
	// It comes before the pool begins, or nobody would lead the runners that the last controller left.
	c.servings, err = newServings(c.inside.ctx, servingParts{Book: book, Pool: c.pool, Jobs: c.jobs, Unfit: c.unfit, Accounts: c.accounts, Profiles: f.Profiles, Beats: c.beats, Log: c.Log})
	if err != nil {
		return err
	}
	c.sets = scalesets.New(scalesets.Parts{
		Entries: entries(f), Architecture: labels.Architecture(c.facts.Architecture), GitHub: Targets{c.accounts}.At, Hold: c.accounts.Hold,
		Book: SetBook{c.store}, Pool: c.servings, Passed: c.beats.begins(state.LoopSessions, "the keeper of the scale sets").passed, Log: c.Log,
	})
	// An image is pulled while there is room for it, and checked by a runner that has its networks. What
	// fails in these two is told, and their loops look again.
	c.disks.passed(c.disks.look(ctx))
	c.networks.look(ctx)
	// Why the last controller let no job begin is known before the check of the machine says anything.
	if err := c.admission.keep(ctx); ctx.Err() == nil {
		c.admission.refused.tell(c.Log, "whether this machine takes jobs", err)
	}
	return context.Cause(ctx) // Nothing begins either once a stop came.
}

// meet asks the engine what it is and has, and writes that down before any image is judged: one that
// passed with another engine would serve.
func (c *controller) meet(ctx context.Context) (self engine.Self, whole runners.Resources, noSwap, err error) {
	asked, enough := context.WithTimeoutCause(ctx, answers, fmt.Errorf("it did not answer in %s", answers))
	defer enough()
	if c.facts, err = c.Engine.Facts(asked); err != nil {
		return self, whole, nil, fmt.Errorf("ask the engine what it is: %w", err)
	}
	if self, err = c.Engine.Self(asked); err != nil {
		return self, whole, nil, fmt.Errorf("find our own container: %w", err)
	}
	e := c.facts
	if !e.Supported {
		c.Log.Warn("this container engine is not one that Runpool supports", "engine", e.Name, "version", e.Version, "oldest", e.Floor)
	}
	if !self.Returns {
		c.Log.Warn(`Docker may leave this container stopped once it ends, and no job begins then until somebody starts it: its restart policy has to be "always"`)
	}
	swap, noSwap := runners.ReadSwap(c.Proc)
	whole = runners.Resources{NanoCPUs: e.Processors, MemoryBytes: e.Memory, SwapBytes: swap}
	if err := c.store.Update(ctx, func(tx *state.Tx) error {
		return tx.RecordEngine(state.Engine{ID: e.ID, Name: e.Name, Version: e.Version, Architecture: e.Architecture, LiveRestore: e.Outlives, Capacity: state.Resources(whole)})
	}); err != nil {
		return self, whole, nil, fmt.Errorf("write down the engine: %w", err)
	}
	return self, whole, noSwap, nil
}

// entries are the addresses of the configuration, each with the profiles that it offers.
func entries(f *config.File) (all []scalesets.Entry) {
	for _, t := range f.Targets {
		var profiles []scalesets.Profile
		for _, p := range f.Profiles {
			if slices.Contains(t.Profiles, p.Name) {
				profiles = append(profiles, scalesets.Profile{Name: p.Name, Labels: p.Labels})
			}
		}
		for _, at := range t.URLs {
			all = append(all, scalesets.Entry{Address: at, RunnerGroup: t.RunnerGroup, Credential: t.Credential, CacheVolume: t.CacheVolume, Profiles: profiles})
		}
	}
	return all
}

// begin has every part work. The sets come last, and take no job before the machine is open.
func (c *controller) begin() {
	go func() {
		defer close(c.pooled)
		c.lost = c.pool.Run(c.inside.ctx, c.halt)
	}()
	for _, loop := range []func(context.Context){c.networks.Run, c.disks.Run, c.images.Run, c.admission.Run, c.isolation, c.staysTheSame, c.history, c.beats.Run} {
		c.inside.running.Go(func() { loop(c.inside.ctx) })
	}
	c.outside.running.Go(func() { c.sets.Keep(c.outside.ctx) })
}

// close lets go of what the controller had, the store last: with it goes the name of its instance,
// and nothing of this controller asks the engine by then.
func (c *controller) close() {
	c.outside.end()
	c.inside.end()
	c.accounts.Close()
	if err := errors.Join(c.Engine.Close(), c.store.Close()); err != nil {
		c.Log.Warn("not all of this controller was closed", "error", err)
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

const (
	repository = "acme/app"
	// stopped is the code of a runner that was asked to end.
	stopped = 143
)

// stand is a machine with its store, its engine and a GitHub, in a bubble of its own.
// All three are the shared fakes, and what is between them is the product.
type stand struct {
	*testing.T
	store  *statetest.Store
	engine *enginetest.Engine
	github *simulator.GitHub
	via    http.RoundTripper
	maker  capsule.Maker
	job    capsule.Job
	log    *slog.Logger

	// lag is how late the helper says that its runner has a job, and stays is how long it
	// goes on when its runner ended. slow is how late it is ready, and broken says that it can start
	// no runner. far is how long a request takes to GitHub.
	lag, stays, slow, far time.Duration
	broken                bool

	mu     sync.Mutex
	said   bytes.Buffer // the log
	states []state.RunnerState
	ends   map[int64]runners.End
	last   int   // the runners that were made
	room   int64 // how many the machine has room for
}

func play(t *testing.T, change func(*simulator.Behavior), body func(s *stand)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		machine, behavior := enginetest.Machine(), simulator.Measured()
		machine.Outlives = true
		if change != nil {
			change(&behavior)
		}
		s := &stand{T: t, store: statetest.New(t), engine: enginetest.New(t, machine), github: simulator.New(behavior), ends: map[int64]runners.End{}, room: 1}
		s.via, s.log = s.github.Transport(t), slog.New(slog.NewTextHandler(s, nil))
		image := engine.Image{Architecture: machine.Architecture, User: "runner", Folder: "/home/runner"}
		image.ID = s.engine.Add(image, map[string]enginetest.Program{protocol.HelperPath: s.helper})
		own := s.engine.Add(engine.Image{Architecture: machine.Architecture}, map[string]enginetest.Program{"/runpool-helper": guide})
		uplink, err := s.engine.Uplink(t.Context(), "one")
		s.must(err)
		s.maker = capsule.Maker{Engine: s.engine, Image: own, Architecture: machine.Architecture, Files: fstest.MapFS{
			"runpool-helper": {Data: []byte("the helper"), Mode: 0o755}, "runpool-tools": {Mode: fs.ModeDir | 0o755}}}
		s.job = capsule.Job{Image: image, Wall: engine.WallNone, Uplink: uplink,
			Limits: engine.Limits{Processors: 2 * engine.Processor, Memory: 4 << 30, Processes: 4096, Log: 10 << 20, Stop: 20 * time.Second, Parent: "one"},
			Reach:  egress.Reach{Closed: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}}
		s.must(s.store.Update(t.Context(), func(tx *state.Tx) error {
			return errors.Join(tx.ProposeImage(state.NewImage{Reference: "java", Digest: "1"}),
				tx.RecordImageCheckPassed("java", "1", "2.339.1"), tx.MakeImageCurrent("java", "1"))
		}))
		body(s)
	})
}

// guide is the gateway of a job.
func guide(ctx context.Context, p enginetest.Process) int {
	if _, err := bufio.NewReader(p.In).ReadBytes('\n'); err != nil {
		return 1
	}
	if protocol.Say(p.Out, protocol.Word{Word: protocol.Ready, Policy: gateway.PolicyVersion}) != nil {
		return 1
	}
	<-ctx.Done()
	return 0
}

// helper is the one of a capsule, whose runner is a program of the simulated GitHub.
func (s *stand) helper(ctx context.Context, p enginetest.Process) int {
	say := func(w protocol.Word) {
		if err := protocol.Say(p.Out, w); err != nil {
			s.Error(err)
		}
	}
	select {
	case <-time.After(s.slow):
	case <-ctx.Done():
		return 1
	}
	say(protocol.Word{Word: protocol.Ready, Runner: "2.339.1"})
	line, err := bufio.NewReader(p.In).ReadString('\n')
	if err != nil {
		return protocol.NoRunner
	}
	for _, r := range s.rows() { // what is written when a credential arrives
		s.mu.Lock()
		s.states = append(s.states, r.State)
		s.mu.Unlock()
	}
	runner, err := s.github.StartRunner(strings.TrimSpace(line))
	if err != nil || s.broken {
		return protocol.NoRunner
	}
	busy, done := runner.Busy(), runner.Done()
	var word, over <-chan time.Time
	for {
		select {
		case <-busy:
			busy, word = nil, time.After(s.lag)
		case <-word:
			say(protocol.Word{Word: protocol.Busy})
			word = time.After(time.Minute)
		case <-done:
			if s.stays == 0 {
				return 0
			}
			done, over = nil, time.After(s.stays)
		case <-over:
			return 0
		case <-p.Stop:
			runner.Stop()
			return stopped
		case <-ctx.Done():
			runner.Stop()
			return 1
		}
	}
}

// set is a scale set, as the product has it.
type set struct {
	client       *githubactions.Client
	name         string
	githubID, id int64
}

func (s *stand) set(name string) set {
	s.Helper()
	client, err := githubactions.NewClient(githubactions.ClientConfig{ConfigURL: "https://github.com/" + repository,
		Credential: credential.Secret{Token: secret.Hide(simulator.Token)}, Transport: s})
	s.must(err)
	s.Cleanup(client.Close)
	made, err := client.EnsureScaleSet(s.Context(), "", name, 0, false, func() error { return nil })
	s.must(err)
	of := set{client: client, name: name, githubID: int64(made.ID)}
	s.must(s.store.Update(s.Context(), func(tx *state.Tx) error {
		row, err := tx.EnsureScaleSet(state.NewScaleSet{
			Target:      state.Target{Server: "github.com", Scope: address.Repository, GitHubID: 41, URL: "https://github.com/" + repository},
			RunnerGroup: state.RunnerGroup{GitHubID: 1}, Profile: name, Architecture: labels.X64})
		of.id = row.ID
		return err
	}))
	return of
}

// queue starts a job that GitHub gives to a set.
func (s *stand) queue(of set, lasts time.Duration) simulator.Run {
	s.Helper()
	session, err := of.client.OpenSession(s.Context(), int(of.githubID), "test")
	s.must(err)
	run := s.github.Queue(simulator.Job{Repository: repository, Labels: []string{of.name}, Lasts: lasts})
	message, err := session.Poll(s.Context(), 10)
	s.must(err)
	s.must(session.Handled(s.Context(), message.ID))
	s.must(session.Close(s.Context()))
	return run
}

// noted is the Book of the product, and keeps what was told of an end: the store shows a
// runner no more once it is over.
type noted struct {
	Book
	s *stand
}

func (n noted) MarkRunnerFinished(ctx context.Context, id int64, end runners.End) error {
	n.s.mu.Lock()
	n.s.ends[id] = end
	n.s.mu.Unlock()
	return n.Book.MarkRunnerFinished(ctx, id, end)
}

// controlled is a set that a controller leads, until stop.
type controlled struct {
	*runners.Life
	s    *stand
	of   set
	late time.Duration // from the row of a new runner until whoever wrote it goes on
	ctx  context.Context
	end  context.CancelFunc
	many sync.WaitGroup
}

// control begins a controller for a set, which goes on from what the store says.
func (s *stand) control(of set, hold *runners.Hold, lasts time.Duration) *controlled {
	s.Helper()
	var last runners.Standing
	s.must(s.store.View(s.Context(), func(v *state.View) error {
		all, err := v.ScaleSets()
		for _, one := range all {
			if one.ID == of.id {
				last = runners.Standing{Failures: one.ConsecutiveStartFailures, StartRetryAt: one.StartRetryAt}
			}
		}
		return err
	}))
	c := &controlled{s: s, of: of}
	c.ctx, c.end = context.WithCancel(s.Context())
	c.Life = runners.New(runners.Parts{
		Book:    noted{Book{s.store.Store}, s},
		Machine: Machine{Maker: s.maker, Instance: "one", Job: func(context.Context, runners.Runner) (capsule.Job, error) { return s.job, nil }},
		GitHub:  GitHub{Client: of.client, ScaleSetGitHubID: int(of.githubID)},
		Hold:    hold, Crew: new(runners.Crew), ScaleSetID: of.id, Lasts: lasts, Log: s.log,
	}, last)
	return c
}

// write gives a runner its row.
func (s *stand) write(name string, purpose runners.Purpose, of set) (r runners.Runner, err error) {
	err = s.store.Update(s.Context(), func(tx *state.Tx) error {
		row, err := tx.AddRunner(state.NewRunner{Name: name, Purpose: state.Purpose(purpose), ScaleSetID: of.id,
			ImageReference: "java", ImageDigest: "1", Size: state.Resources{NanoCPUs: 1, MemoryBytes: 1}}, state.Resources{NanoCPUs: s.room, MemoryBytes: s.room})
		r = runnerOf(row)
		return err
	})
	return r, err
}

// start gives a runner its row and leads it, and says which row it is.
func (c *controlled) start(purpose runners.Purpose) (id int64) {
	c.s.Helper()
	c.s.last++
	name := fmt.Sprintf("runner-%d", c.s.last)
	r, err := c.Crew.Add(name, func() (runners.Runner, error) {
		r, err := c.s.write(name, purpose, c.of)
		time.Sleep(c.late) //nolint:forbidigo // in a bubble it moves the simulated clock, and waits for no machine
		return r, err
	})
	c.s.must(err)
	c.many.Go(func() { c.Start(c.ctx, r) })
	return r.ID
}

// lead takes up a runner that another controller started.
func (c *controlled) lead(r state.Runner) {
	c.many.Go(func() { c.Lead(c.ctx, runnerOf(r)) })
}

// keep has the controller look for whom nobody leads, in its set and in others that it has.
func (c *controlled) keep(others ...*controlled) {
	lives := map[int64]*runners.Life{c.of.id: c.Life}
	for _, other := range others {
		other.Crew, lives[other.of.id] = c.Crew, other.Life
	}
	k := runners.Keeper{Book: c.Book, Machine: c.Machine, Crew: c.Crew, Life: func(id int64) *runners.Life { return lives[id] }, Log: c.s.log}
	c.many.Go(func() { k.Keep(c.ctx) })
}

// stop ends the controller, and nothing else.
func (c *controlled) stop() {
	c.end()
	c.many.Wait()
}

// pass lets the clock of the bubble go on, with all that is to happen meanwhile.
func (s *stand) pass(d time.Duration) {
	time.Sleep(d) //nolint:forbidigo // in a bubble it moves the simulated clock, and waits for no machine
	synctest.Wait()
}

func (s *stand) must(err error) {
	s.Helper()
	if err != nil {
		s.Fatal(err)
	}
}

// rows are the runners that the store still shows, by their row.
func (s *stand) rows() map[int64]state.Runner {
	rows := map[int64]state.Runner{}
	if err := s.store.View(s.Context(), func(v *state.View) error {
		all, err := v.Runners()
		for _, r := range all {
			rows[r.ID] = r
		}
		return err
	}); err != nil {
		s.Error(err)
	}
	return rows
}

func (s *stand) end(id int64) runners.End {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ends[id]
}

// calls is how many times GitHub was asked something.
func (s *stand) calls(route simulator.Route) (n int) {
	for _, call := range s.github.Calls() {
		if call.Route == route {
			n++
		}
	}
	return n
}

// quiet says what the runners left behind, on the machine, in the store and at GitHub.
func (s *stand) quiet(but ...simulator.Rule) {
	s.Helper()
	for _, left := range s.engine.Left() {
		if left.Owner.Runner != "" {
			s.Errorf("the %s %s is left", left.Kind, left.Name)
		}
	}
	for _, r := range s.rows() {
		if r.RemovedAt.IsZero() || r.AbsentAtGitHubSince.IsZero() {
			s.Errorf("the runner %s is %s, and it is absent at GitHub since %v", r.Name, r.State, r.AbsentAtGitHubSince)
		}
	}
	for _, breach := range s.github.Quiet() {
		if !slices.Contains(but, breach.Rule) {
			s.Error(breach)
		}
	}
}

// RoundTrip brings a request to the simulated GitHub, which answers at once.
func (s *stand) RoundTrip(r *http.Request) (*http.Response, error) {
	<-time.After(s.far)
	return s.via.RoundTrip(r)
}

// Write keeps the log.
func (s *stand) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.said.Write(p)
}

func (s *stand) logged() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.said.String()
}

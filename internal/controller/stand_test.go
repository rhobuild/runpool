// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/gateway/gatewaytest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/runners"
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

	gateways *gatewaytest.Gateways // of the jobs, once they are guided

	// lag is how late the helper says that its runner has a job, and stays is how long it
	// goes on when its runner ended. slow is how late it is ready, and broken says that it can start
	// no runner. cancels is how long a runner takes to end its job once it is stopped, and far how long
	// a request takes to GitHub.
	lag, stays, slow, cancels, far time.Duration
	broken                         bool
	refuses                        protocol.Word                      // what the helper says instead of being ready, or nothing
	tries                          func(protocol.Order) protocol.Word // what it says so once it tried what a job does

	files map[string]config.Files // of each profile that has any, by its name

	given atomic.Int64 // the credentials that arrived

	mu     sync.Mutex
	image  runners.Image            // in force for each profile
	bare   string                   // the profile that has none
	began  map[string]runners.Image // in which the capsule of each runner was made
	said   bytes.Buffer             // the log
	states []state.RunnerState
	ends   map[int64]runners.End
	last   int   // the runners that were made
	room   int64 // how many the machine has room for
}

func play(t *testing.T, change func(*simulator.Behavior), body func(s *stand)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		behavior := simulator.Measured()
		if change != nil {
			change(&behavior)
		}
		body((&stand{T: t, github: simulator.New(behavior)}).beside(true))
	})
}

// beside is another machine for the same GitHub. outlives says whether its containers go on while its
// engine restarts.
func (s *stand) beside(outlives bool) *stand {
	t, machine := s.T, enginetest.Machine()
	machine.Outlives = outlives
	s = &stand{T: t, store: statetest.New(t), engine: enginetest.New(t, machine), github: s.github, ends: map[int64]runners.End{}, room: 1,
		began: map[string]runners.Image{}}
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
	s.force("1")
	return s
}

// force puts an image of the one reference in force, for the runners that come after.
func (s *stand) force(digest string) {
	s.Helper()
	image := runners.Image{Reference: "java", Digest: digest, RunnerVersion: "2.339.1"}
	s.must(s.store.Update(s.Context(), func(tx *state.Tx) error {
		return errors.Join(tx.ProposeImage(state.NewImage{Reference: image.Reference, Digest: digest}),
			tx.RecordImageCheckPassed(image.Reference, digest, image.RunnerVersion), tx.MakeImageCurrent(image.Reference, digest))
	}))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.image = image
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

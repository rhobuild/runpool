// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// site is a machine on which controllers start: its engine, the names that it gives, and
// a disk that a job may have filled.
type site struct {
	*testing.T
	*enginetest.Engine
	image string

	uplinks map[string]bool // the instances that have one

	mu    sync.Mutex
	names map[string]bool
	fills string // the runner whose work leaves the disk no room for as long as it is there
	said  bytes.Buffer
}

// works is how long a program goes on that ends by itself.
const works = 10 * time.Minute

func atSite(t *testing.T, body func(s *site)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		s := &site{T: t, Engine: enginetest.New(t, enginetest.Machine()), uplinks: map[string]bool{}, names: map[string]bool{}}
		s.image = s.Add(engine.Image{Architecture: "amd64"}, map[string]enginetest.Program{
			"/ends": func(ctx context.Context, _ enginetest.Process) int {
				work, enough := context.WithTimeout(ctx, works)
				defer enough()
				<-work.Done()
				return 7
			},
			"/runs": func(ctx context.Context, _ enginetest.Process) int { <-ctx.Done(); return 0 },
		})
		s.Inside(engine.Self{Container: "ours", OnMachine: true})
		body(s)
	})
}

func (s *site) take(_ context.Context, instance string) (io.Closer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.names[instance] {
		return nil, ErrNotAlone
	}
	s.names[instance] = true
	return named(func() { s.mu.Lock(); defer s.mu.Unlock(); delete(s.names, instance) }), nil
}

// named is a name that somebody has until it is closed.
type named func()

func (n named) Close() error { n(); return nil }

func (s *site) full() bool {
	return s.fills != "" && slices.ContainsFunc(s.Left(), func(o engine.Object) bool {
		return o.Owner.Runner == s.fills && o.Owner.Part == engine.PartWork
	})
}

// starts begins a controller on a folder, which asks an engine that is that of the site
// or stands before it.
func (s *site) starts(dir string, e Engine) (*state.Store, error) {
	log := slog.New(slog.NewTextHandler(&s.said, nil))
	return start{engine: e, log: log, take: s.take, open: statetest.OnDisk(s.full)}.state(s.Context(), dir)
}

// takes gives the store of a folder to a command in the place of the controller, as
// TakeState does on a machine that gives names.
func (s *site) takes(dir string) (*state.Store, error) {
	return start{engine: s, take: s.take, open: state.OpenExisting}.state(s.Context(), dir)
}

// doors are the two ways to a store as the product has them, with the names that this
// system gives.
func (s *site) doors() map[string]func(dir string) (*state.Store, error) {
	return map[string]func(dir string) (*state.Store, error){
		"a controller": func(dir string) (*state.Store, error) {
			return OpenState(s.Context(), dir, s, slog.New(slog.DiscardHandler))
		},
		"a command": func(dir string) (*state.Store, error) { return TakeState(s.Context(), dir, "ours", s) },
	}
}

func (s *site) opens(dir string) *state.Store {
	s.Helper()
	store, err := s.starts(dir, s)
	s.must(err)
	s.Cleanup(func() { store.Close() })
	return store
}

func (s *site) refuses(dir string, e Engine, want error) {
	s.Helper()
	store, err := s.starts(dir, e)
	if err == nil {
		store.Close()
		s.Fatal("the controller started")
	}
	if !errors.Is(err, want) {
		s.Errorf("the refusal is %v; want %v", err, want)
	}
}

func (s *site) must(err error) {
	s.Helper()
	if err != nil {
		s.Fatal(err)
	}
}

// served gives a folder with the store of a controller that ended.
func (s *site) served() (dir, instance string) {
	s.Helper()
	dir = s.TempDir()
	store, err := s.starts(dir, s)
	s.must(err)
	instance = store.Instance()
	s.must(store.Close())
	return dir, instance
}

// limits are those of any container.
var limits = engine.Limits{Processors: engine.Processor, Memory: 1 << 30, Processes: 64, Log: 1 << 20, Stop: time.Second}

// runner makes all that a runner has on the machine, with a cache volume, and starts its
// program, or none. One that ends has ended.
func (s *site) runner(instance, name, program string) {
	s.Helper()
	ctx, cache := s.Context(), "cache-of-"+name
	owner := func(part engine.Part) engine.Owner {
		return engine.Owner{Instance: instance, Part: part, Runner: name}
	}
	uplink, err := s.Uplink(ctx, instance)
	s.must(err)
	s.uplinks[instance] = true
	s.must(s.MakeVolume(ctx, cache, owner(engine.PartCache)))
	network, err := s.OpenJobNetwork(ctx, uplink, engine.Container{Name: name + "-gateway", Owner: owner(engine.PartGateway), Image: s.image,
		Program: []string{"/runs"}, Rights: engine.RightsGateway, ReadOnly: true, Limits: limits})
	s.must(err)
	made := engine.Container{Name: name + "-capsule", Owner: owner(engine.PartCapsule), Image: s.image, Program: []string{"/runs"},
		Network: network.ID, Rights: engine.RightsJob, Wall: engine.WallNone, Volumes: map[string]string{"/var/lib/docker": "", "/cache": cache}, Limits: limits}
	if program != "" {
		made.Program = []string{program}
	}
	id, err := s.Create(ctx, made)
	s.must(err)
	if program != "" {
		s.must(s.Start(ctx, id))
	}
	if program == "/ends" {
		_, err := s.Wait(ctx, id)
		s.must(err)
	}
}

// capsule gives how the capsule of a runner stands.
func (s *site) capsule(runner string) (found engine.State) {
	for _, o := range s.Left() {
		if o.Owner.Runner == runner && o.Owner.Part == engine.PartCapsule {
			found = o.State
		}
	}
	return found
}

// has says of which runners the machine has all, and fails for one of which it has a part,
// and for a lost one of what outlives them.
func (s *site) has() (runners []string) {
	s.Helper()
	parts, uplinks, caches := map[string]int{}, 0, 0
	for _, o := range s.Left() {
		switch o.Owner.Part {
		case engine.PartUplink:
			uplinks++
		case engine.PartCache:
			caches++
		case engine.PartCapsule, engine.PartWork, engine.PartGateway, engine.PartNetwork:
			parts[o.Owner.Runner]++
		case engine.PartProof:
		}
	}
	for name, n := range parts {
		runners = append(runners, name)
		if n != 4 {
			s.Errorf("of the runner %s there are %d objects", name, n)
		}
	}
	if made := s.Calls(enginetest.MakeVolume); caches != made || uplinks != len(s.uplinks) {
		s.Errorf("there are %d cache volumes of %d, and %d uplinks of %d", caches, made, uplinks, len(s.uplinks))
	}
	slices.Sort(runners)
	return runners
}

func (s *site) hasStill(runners ...string) {
	s.Helper()
	if left := s.has(); !slices.Equal(left, runners) {
		s.Errorf("the machine has the runners %v; want %v", left, runners)
	}
}

// line is what the log says of a runner.
func (s *site) line(runner string) (found string) {
	for line := range strings.Lines(s.said.String()) {
		if strings.Contains(line, "runner="+runner+" ") || strings.HasSuffix(line, "runner="+runner+"\n") {
			found += line
		}
	}
	return found
}

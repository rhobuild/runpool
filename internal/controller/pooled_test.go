// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// pooled is a controller that runs the whole machine over the parts of the product, until kill.
type pooled struct {
	*runners.Pool
	s    *stand
	end  context.CancelFunc
	many sync.WaitGroup
}

// one is the size of each runner here, of which the machine takes as many as the stand has room for.
var one = runners.Resources{NanoCPUs: 1, MemoryBytes: 1}

// pool begins one that serves some sets.
func (s *stand) pool(sets ...set) *pooled {
	s.Helper()
	p := &pooled{s: s, Pool: runners.NewPool(runners.Shared{Book: s.book(), Machine: s.machine(), Passes: func(string) func(error) { return func(error) {} },
		Whole: runners.Resources{NanoCPUs: s.room, MemoryBytes: s.room}, Instance: "one", Log: s.log})}
	for _, of := range sets {
		github, hold := s.asks(of), new(runners.Hold)
		s.must(p.Serve(runners.Served{ScaleSetID: of.id, Profile: of.name, Size: one, Lasts: day,
			GitHub: func() (runners.GitHub, *runners.Hold) { return github, hold }}))
	}
	p.Admit(true)
	ctx, end := context.WithCancel(s.Context())
	p.end = end
	p.many.Go(func() {
		if err := p.Run(ctx, nil); err != nil {
			s.Error(err)
		}
	})
	s.pass(0)
	return p
}

// kill ends it, and nothing else.
func (p *pooled) kill() {
	p.end()
	p.many.Wait()
}

// works has a set have a job, for which the pool starts a runner.
func (p *pooled) works(of set, lasts time.Duration) simulator.Run {
	p.s.Helper()
	run := p.s.queue(of, lasts)
	p.Heard(of.id, 1, false)
	p.s.pass(0)
	return run
}

// images are those of the one reference, by their digest.
func (s *stand) images() map[string]state.Image {
	s.Helper()
	images := map[string]state.Image{}
	s.must(s.store.View(s.Context(), func(v *state.View) error {
		all, err := v.Images()
		for _, one := range all {
			images[one.Digest] = one
		}
		return err
	}))
	return images
}

// failures are the starts that failed in a row, of a set and of the image that is in force.
func (s *stand) failures(of set) (ofSet, ofImage int) {
	s.Helper()
	s.must(s.store.View(s.Context(), func(v *state.View) error {
		all, err := v.ScaleSets()
		for _, one := range all {
			if one.ID == of.id {
				ofSet = one.ConsecutiveStartFailures
			}
		}
		return err
	}))
	return ofSet, s.images()[s.image.Digest].ConsecutiveStartFailures
}

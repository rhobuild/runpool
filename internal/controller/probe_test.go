// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// checked is what a probe of an image said.
type checked struct {
	runner  runners.Runner
	version string
	trouble error // the last that it was told
	err     error
	over    bool
}

// check has the controller try an image that is not in force.
func (p *pooled) check(digest string, stays time.Duration) *checked {
	p.s.Helper()
	p.s.must(p.s.store.Update(p.s.Context(), func(tx *state.Tx) error {
		return tx.ProposeImage(state.NewImage{Reference: "java", Digest: digest})
	}))
	return p.tries(digest, stays)
}

// tries has it try any image, and keeps the capsule for a while.
func (p *pooled) tries(digest string, stays time.Duration) *checked {
	said, machine := new(checked), p.s.machine()
	p.many.Go(func() {
		err := p.Probe(p.s.Context(), runners.Trial{Profile: "linux", Size: one,
			Image: runners.Image{Reference: "java", Digest: digest}, Lasts: time.Hour, Run: func(ctx context.Context, r runners.Runner) error {
				version, err := machine.Try(ctx, r, false, func(err error) {
					p.s.mu.Lock()
					defer p.s.mu.Unlock()
					said.trouble = err
				})
				said.runner, said.version = r, version
				select {
				case <-time.After(stays):
					return err
				case <-ctx.Done():
					return ctx.Err()
				}
			}})
		said.err, said.over = err, true
	})
	p.s.pass(0)
	return said
}

// TestAnImageIsTriedByAProbe that gives the version of its runner, or that the image lacks something,
// which is told from a machine that is out of order. What comes of it is for whoever asked: the store
// counts no start for it.
func TestAnImageIsTriedByAProbe(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		says    protocol.Word
		cannot  protocol.Word // to a job, as a try shows
		slow    time.Duration
		falls   bool // the engine does for a moment, which ends nothing
		version string
		unfit   bool
	}{
		"it works":            {version: "2.339.1"},
		"its engine falls":    {slow: time.Minute, falls: true, version: "2.339.1"},
		"it lacks a program":  {says: lacking, unfit: true},
		"no job builds in it": {cannot: failed(tooOld)},
		"its Docker is slow":  {says: failed("Docker did not answer: it had 2m0s, and it said nothing"), slow: 2 * time.Minute},
		"nothing is heard":    {slow: time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				p := s.pool()
				s.refuses, s.tries, s.slow = tc.says, func(protocol.Order) protocol.Word { return tc.cannot }, tc.slow
				if tc.falls {
					s.engine.Break(enginetest.Output, enginetest.Times(2, engine.ErrUnavailable))
				}
				probe := p.check("2", time.Second)
				if r := s.rows()[1]; r.Purpose != state.ForProbe || r.ScaleSetID != 0 || r.Profile != "linux" || r.ImageDigest != "2" {
					s.Errorf("the store has %+v", r)
				}
				s.pass(10 * time.Minute)
				if !probe.over || probe.version != tc.version || (probe.err == nil) != (tc.version != "") || errors.Is(probe.err, runners.ErrUnfit) != tc.unfit {
					s.Errorf("it gives %q and %v", probe.version, probe.err)
				}
				if (probe.trouble != nil) != tc.falls {
					s.Errorf("whoever tries it is told of %v", probe.trouble)
				}
				if image := s.images()["2"]; image.ConsecutiveStartFailures != 0 || image.State != state.ImageCandidate || s.began[probe.runner.Name].Digest != "2" {
					s.Errorf("its capsule was made in %+v, and the store has %+v", s.began[probe.runner.Name], image)
				}
				var last state.Runner
				s.must(s.store.View(s.Context(), func(v *state.View) (err error) { last, err = v.Runner(1); return err }))
				if last.State != state.RunnerRemoved || last.ExitCode != nil {
					s.Errorf("of its runner the store has %+v", last)
				}
				if rows := s.rows(); len(rows) != 0 || len(s.github.Calls()) != 0 {
					s.Errorf("the store has %+v, and GitHub was asked %v", rows, s.github.Calls())
				}
				p.kill()
				s.quiet()
			})
		})
	}
}

// TestAProbeAndAKillBetweenItsWrites leave nothing: the next controller removes what there is of it,
// whatever the store had by then, and a job has its room.
func TestAProbeAndAKillBetweenItsWrites(t *testing.T) {
	t.Parallel()
	const writes = 4 // its row, that it finished, and in any order that GitHub has none and that it is removed
	for taken := range writes + 1 {
		for how, fault := range map[string]statetest.Fault{"it refuses": statetest.Always(errDisk), "it never answers": statetest.Never(),
			"its answer is lost": statetest.Done(1, errDisk)} {
			t.Run(fmt.Sprintf("%s/after %d", how, taken), func(t *testing.T) {
				play(t, nil, func(s *stand) {
					of := s.set("linux")
					p := s.pool(of)
					s.force("2")
					mend := s.store.Break(statetest.Writes, fault.After(taken))
					probe := p.tries("2", time.Minute)
					s.pass(time.Minute + time.Second)
					if taken > 0 && (!probe.over || probe.err != nil) {
						s.Errorf("it gave %v", probe.err)
					}
					p.kill()
					mend()
					if taken == 0 && probe.err == nil {
						s.Error("with no row it is taken for a good one")
					}
					s.store = s.store.Restart()
					told := s.logged()
					next := s.pool(of)
					s.pass(2 * time.Second)
					if rows := s.rows(); len(rows) != 0 {
						s.Errorf("the store has %+v", rows)
					}
					next.works(of, time.Minute)
					s.pass(5 * time.Minute)
					next.kill()
					if more := strings.TrimPrefix(s.logged(), told); more != "" {
						s.Errorf("the next controller logs %s", more)
					}
					s.quiet()
				})
			})
		}
	}
}

// TestAKillDuringAProbe leaves its capsule to the next controller, which removes it.
func TestAKillDuringAProbe(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		p := s.pool()
		probe := p.check("2", time.Hour)
		s.pass(time.Minute)
		p.kill()
		if !errors.Is(probe.err, runners.ErrStopped) || s.has("one", probe.runner.Name) == 0 || len(s.rows()) != 1 {
			s.Errorf("it gave %v, and the machine has %d things of it", probe.err, s.has("one", probe.runner.Name))
		}
		p = s.pool()
		s.pass(time.Second)
		if n := s.has("one", probe.runner.Name); n != 0 || len(s.rows()) != 0 {
			s.Errorf("the machine has %d things of it, and the store has %+v", n, s.rows())
		}
		p.kill()
	})
}

// TestAProbeOfAnImageThatRetires is given up at once, since the store takes no row for it.
func TestAProbeOfAnImageThatRetires(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		p := s.pool()
		if probe := p.tries("9", 0); !errors.Is(probe.err, runners.ErrOver) {
			s.Errorf("of one that the store does not have it gives %v", probe.err)
		}
		s.retireImages()
		if probe := p.tries("1", 0); !errors.Is(probe.err, runners.ErrOver) {
			s.Errorf("of one that retires it gives %v", probe.err)
		}
		p.kill()
	})
}

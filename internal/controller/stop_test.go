// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/gateway/gatewaytest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// guided has the gateways of the stand take a later policy, as the next controller gives them one.
func (s *stand) guided() {
	s.gateways = new(gatewaytest.Gateways)
	s.maker.Image = s.engine.Add(engine.Image{Architecture: "amd64"}, map[string]enginetest.Program{"/runpool-helper": s.gateways.Program})
}

// alive are the containers of runners.
func (s *stand) alive() (n int) {
	for _, one := range s.engine.Left() {
		if one.Kind == engine.KindContainer && one.State.Running {
			n++
		}
	}
	return n
}

// TestAJobOutlivesItsController, stopped or killed: the next one leads it to its end, also while GitHub
// refuses each call and no set serves. After a stop GitHub gives this machine no more jobs.
func TestAJobOutlivesItsController(t *testing.T) {
	t.Parallel()
	for name, stops := range map[string]bool{"stopped": true, "killed": false} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.guided()
				f := s.asked()
				p := s.run(s.parts(f))
				run := s.runs(10*time.Minute, "linux")
				s.pass(5 * time.Minute)
				if stops {
					p.leaves()
				} else {
					p.dies()
				}
				if open := s.sessions(); stops && len(open) != 0 || s.alive() != 2 {
					s.Errorf("it left the sessions %v, and %d containers; want those of the job and its gateway", open, s.alive())
				}
				mend := s.github.Break(simulator.Everything, simulator.Always(501))
				next := s.run(s.parts(f))
				s.pass(8 * time.Minute)
				for _, r := range s.rows() {
					if r.ExitCode == nil || *r.ExitCode != 0 || r.RemovedAt.IsZero() {
						s.Errorf("the runner is %+v", r)
					}
				}
				if n := s.alive(); n != 0 {
					s.Errorf("the machine has %d containers", n)
				}
				mend()
				if s.pass(15 * time.Minute); !s.succeeded(run) {
					s.Errorf("its job is %+v", s.github.Job(run))
				}
				next.leaves()
				s.quiet()
			})
		})
	}
}

// TestTheWholeStopsInTime, also when nobody answers. The state says that it stopped, though nothing was to
// be waited for.
func TestTheWholeStopsInTime(t *testing.T) {
	t.Parallel()
	for name, silent := range map[string]bool{"no address is served": false, "nobody answers": true} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				f := s.asked()
				if !silent {
					f.Targets = nil
				}
				p := s.run(s.parts(f))
				s.runs(time.Hour, "linux")
				s.pass(2 * time.Minute)
				if silent {
					s.github.Break(simulator.Everything, simulator.Never())
					s.engine.Break(enginetest.Everything, enginetest.Never())
					s.store.Break(statetest.Everything, statetest.Never())
				}
				s.pass(90 * time.Second)
				p.leaves()
				if now := s.admitted(); !silent && now.Code != stopping {
					s.Errorf("the stop left the machine %+v", now)
				}
				if one := s.sign(state.LoopSessions); !silent && time.Since(one.LastHeartbeatAt) > 3*time.Minute {
					s.Errorf("with no address the sign of the sessions is %+v", one)
				}
			})
		})
	}
}

// TestAStartThatIsRefusedChangesNothing, neither at GitHub nor in the engine. One that is stopped is no
// fault, and waits neither for an engine that is silent nor for a disk that hangs.
func TestAStartThatIsRefusedChangesNothing(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		mend, mended := s.engine.Break(enginetest.Everything, enginetest.Never()), make(chan struct{})
		silent, hangs := s.parts(s.asked()), s.parts(s.asked())
		hangs.Open = func(context.Context) (*state.Store, error) { <-mended; return nil, errors.New("it was away") }
		for _, parts := range []Parts{silent, hangs} {
			p := s.run(parts)
			s.pass(time.Second)
			if took := p.leaves(); took > 10*time.Second {
				s.Errorf("the stop took %s", took)
			}
		}
		mend()
		close(mended)
		no := errors.New("no such container")
		s.engine.Break(enginetest.Self, enginetest.Always(no))
		had := len(s.engine.Left())
		p := s.run(s.parts(s.asked()))
		if err := p.ends(time.Minute); !errors.Is(err, no) {
			s.Errorf("it ended with: %v", err)
		}
		if n := len(s.github.Calls()); n != 0 || len(s.engine.Left()) != had {
			s.Errorf("GitHub was asked %d times, and the engine has %v", n, s.engine.Left())
		}
		p.dies()
	})
}

// TestAFailedLoopEndsTheProgram, which says why and leaves in order first: whoever starts it again may
// give it an engine that answers.
func TestAFailedLoopEndsTheProgram(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		p := s.run(s.parts(s.asked()))
		s.pass(time.Minute)
		s.engine.Break(enginetest.Everything, enginetest.Never())
		const why = "the engine has not answered"
		if err := p.ends(13 * time.Minute); err == nil || !strings.Contains(err.Error(), why) || !strings.Contains(s.logged(), why) {
			s.Errorf("it ended with: %v, and the log says\n%s", err, s.logged())
		}
		if open := s.sessions(); len(open) != 0 {
			s.Errorf("it left the sessions %v", open)
		}
		p.dies()
	})
}

// TestALookThatStandsStillEndsTheProgram: the machine takes no job by then, and only a new process has
// another look.
func TestALookThatStandsStillEndsTheProgram(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		parts, mended := s.parts(s.asked()), make(chan struct{})
		var stands atomic.Bool
		read := parts.Networks
		parts.Networks = func(ctx context.Context) (hostnet.Networks, error) {
			if stands.Load() {
				<-mended
			}
			return read(ctx)
		}
		p := s.run(parts)
		s.pass(time.Minute)
		stands.Store(true)
		if err := p.ends(still + 3*time.Minute); err == nil || !strings.Contains(err.Error(), "the look at the networks") {
			s.Errorf("it ended with: %v", err)
		}
		close(mended)
		p.dies()
	})
}

// hanging is a log on a disk that does not take one of its lines until it is mended.
type hanging struct {
	slog.Handler
	line   string
	mended <-chan struct{}
}

func (h hanging) Handle(ctx context.Context, r slog.Record) error {
	if r.Message == h.line {
		<-h.mended
	}
	return h.Handler.Handle(ctx, r)
}

// TestADiskThatHangsHoldsNoEnd: what stands still ends the program, also when it is stopping by then and
// the store never closes, and when all that is not taken is a line of the log.
func TestADiskThatHangsHoldsNoEnd(t *testing.T) {
	t.Parallel()
	for name, log := range map[string]bool{"the state, while it stops": false, "a line of the log": true} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				parts, mended := s.parts(s.asked()), make(chan struct{})
				if log {
					parts.Log = slog.New(hanging{s.log.Handler(), "this machine takes jobs", mended})
				}
				p := s.run(parts)
				s.pass(time.Minute)
				mend := func() {}
				if !log {
					mend = s.store.Break(statetest.Commits, statetest.Hangs())
					close(p.stop)
				}
				if err := p.ends(still + time.Minute); err == nil || !strings.Contains(err.Error(), "stands still") {
					s.Errorf("it ended with: %v", err)
				}
				mend()
				close(mended)
				p.dies()
			})
		})
	}
}

// TestTheHistoryEndsByItsAge, while the controller serves, and what is younger stays.
func TestTheHistoryEndsByItsAge(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		ran := func(name string) (r state.Runner) {
			s.must(s.store.Update(s.Context(), func(tx *state.Tx) (err error) {
				size := state.Resources{NanoCPUs: 1, MemoryBytes: 1}
				r, err = tx.AddRunner(state.NewRunner{Name: name, Purpose: state.ForProbe, Profile: "linux", ImageReference: "java", ImageDigest: "1", Size: size}, size)
				return errors.Join(err, tx.MarkRunnerFinished(r.ID, state.End{NoJob: true}), tx.MarkRunnerRemoved(r.ID))
			}))
			return r
		}
		has := func(r state.Runner) bool {
			err := s.store.View(s.Context(), func(v *state.View) error { _, err := v.Runner(r.ID); return err })
			if err != nil && !errors.Is(err, state.ErrNotFound) {
				s.Error(err)
			}
			return err == nil
		}
		old := ran("old")
		s.pass(time.Hour)
		young := ran("young")
		f := s.asked()
		f.Targets, f.History.MaxAge = nil, 2*time.Hour
		p := s.run(s.parts(f))
		if s.pass(time.Minute); !has(old) {
			s.Error("the old one ended before its age")
		}
		if s.pass(time.Hour); has(old) || !has(young) {
			s.Errorf("the old one is there: %t, and the young one: %t", has(old), has(young))
		}
		p.leaves()
	})
}

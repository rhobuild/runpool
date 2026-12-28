// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// day is how long a job may run where no test is about it.
const day = 24 * time.Hour

var errDisk = errors.New("the disk is full")

// TestARunnerIsWrittenAsRegisteredBeforeItsCredentialIsSent, and that is sent once: a controller
// that ends between the two would leave a job on a runner that the next one takes for idle.
func TestARunnerIsWrittenAsRegisteredBeforeItsCredentialIsSent(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		run := s.queue(of, 10*time.Minute)
		id := s.control(of, new(runners.Hold), day).start(runners.Job)
		s.pass(time.Hour)
		if len(s.states) != 1 || s.states[0] != state.RunnerRegistered {
			s.Errorf("as its credential arrived, the store had %q", s.states)
		}
		if n := s.engine.Calls(enginetest.Input); n != 2 {
			s.Errorf("%d lines were given; want a policy and a credential", n)
		}
		r := s.rows()[id]
		if got := s.github.Job(run); got.Result != simulator.Succeeded || got.Runner != r.Name {
			s.Errorf("the job is %+v", got)
		}
		if r.ExitCode == nil || *r.ExitCode != 0 || r.StopReason != "" || r.FirstBusyAt.IsZero() || r.GitHubID == 0 {
			s.Errorf("the store has %+v", r)
		}
		s.quiet()
	})
}

// TestNoCredentialIsSentWhenAStepIsNotWritten: a runner that GitHub made is taken out of it, and
// GitHub is asked for none before it is written that the runner is provisioned.
func TestNoCredentialIsSentWhenAStepIsNotWritten(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ writes, asks int }{"that it is registered": {2, 1}, "that it is provisioned": {1, 0}} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				c := s.control(s.set("linux"), new(runners.Hold), day)
				s.store.Break(statetest.Writes, statetest.Times(1, errDisk).After(tc.writes))
				id := c.start(runners.Job)
				s.pass(time.Minute)
				if n := s.calls(simulator.JIT); len(s.states) != 0 || n != tc.asks {
					s.Errorf("%d credentials arrived, and GitHub was asked for %d", len(s.states), n)
				}
				if end := s.end(id); end.ExitCode != nil || !end.NoJob {
					s.Errorf("it finished with %+v", end)
				}
				s.quiet()
			})
		})
	}
}

// TestAFailedStartAsksGitHubForNothing, whichever of its steps fails.
func TestAFailedStartAsksGitHubForNothing(t *testing.T) {
	t.Parallel()
	for _, step := range []enginetest.Call{enginetest.OpenJobNetwork, enginetest.Create, enginetest.Copy, enginetest.Start} {
		t.Run(string(step), func(t *testing.T) {
			play(t, nil, func(s *stand) {
				of := s.set("linux")
				before := len(s.github.Calls())
				s.engine.Break(step, enginetest.Done(1, engine.ErrUnavailable))
				s.control(of, new(runners.Hold), day).start(runners.Job)
				s.pass(time.Hour)
				if asked := s.github.Calls()[before:]; len(asked) != 0 {
					s.Errorf("GitHub was asked %v", asked)
				}
				s.quiet()
			})
		})
	}
}

// TestALostAnswerLeavesNoRunner: GitHub made one, and nobody has its id.
func TestALostAnswerLeavesNoRunner(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		c := s.control(s.set("linux"), new(runners.Hold), day)
		s.github.Break(simulator.JIT, simulator.Done(1, http.StatusNotImplemented))
		c.start(runners.Job)
		s.pass(time.Minute)
		if len(s.states) != 0 || s.calls(simulator.RemoveRunner) != 1 {
			s.Errorf("%d credentials arrived, and GitHub was asked %d times to remove a runner", len(s.states), s.calls(simulator.RemoveRunner))
		}
		s.quiet()
	})
}

// TestAPlaceIsFreeWithGitHubDown: the machine has the room of one runner, and the next one
// gets it when a job ends, whatever GitHub answers.
func TestAPlaceIsFreeWithGitHubDown(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.queue(of, 10*time.Minute)
		c := s.control(of, new(runners.Hold), day)
		first := c.start(runners.Job)
		s.pass(5 * time.Minute)
		mend := s.github.Break(simulator.Everything, simulator.Never())
		s.pass(6 * time.Minute)
		r := s.rows()[first]
		if r.State != state.RunnerRemoved || !r.AbsentAtGitHubSince.IsZero() {
			s.Errorf("the first is %s, and it is absent at GitHub since %v", r.State, r.AbsentAtGitHubSince)
		}
		// The store refuses it while there is no room. It is a probe, since of two that ask one
		// client for a new token the second waits on a lock, where the clock of a bubble stands.
		c.start(runners.Probe)
		s.pass(time.Hour)
		c.stop() // The next controller goes on to take it out of GitHub.
		c = s.control(of, new(runners.Hold), day)
		for _, r := range s.rows() {
			c.lead(r)
		}
		mend()
		s.pass(time.Hour)
		over := make(chan struct{})
		go func() { c.many.Wait(); close(over) }()
		s.pass(0)
		select {
		case <-over:
		default:
			s.Error("a removed runner that is absent at GitHub is still led")
		}
		s.quiet(simulator.CallRepeated) // a call with no answer in 30 s is a failure of that moment
	})
}

// TestNoFailureEndsAJob, whatever fails while it runs and however often.
func TestNoFailureEndsAJob(t *testing.T) {
	t.Parallel()
	lost := engine.ErrUnavailable
	for name, fail := range map[string]func(s *stand) (mend func()){
		"store/once":          func(s *stand) func() { return s.store.Break(statetest.Everything, statetest.Times(1, errDisk)) },
		"store/always":        func(s *stand) func() { return s.store.Break(statetest.Everything, statetest.Always(errDisk)) },
		"store/never answers": func(s *stand) func() { return s.store.Break(statetest.Everything, statetest.Never()) },
		"store/done and an error": func(s *stand) func() {
			return s.store.Break(statetest.Everything, statetest.Done(1, errDisk))
		},
		"docker/once":              func(s *stand) func() { return s.engine.Break(enginetest.Everything, enginetest.Times(1, lost)) },
		"docker/always":            func(s *stand) func() { return s.engine.Break(enginetest.Everything, enginetest.Always(lost)) },
		"docker/never answers":     func(s *stand) func() { return s.engine.Break(enginetest.Everything, enginetest.Never()) },
		"docker/done and an error": func(s *stand) func() { return s.engine.Break(enginetest.Everything, enginetest.Done(1, lost)) },
		"docker/endless":           func(s *stand) func() { return s.engine.Break(enginetest.Output, enginetest.Endless()) },
		"docker/killed":            func(s *stand) func() { return s.engine.Down(true) },
		"github/once": func(s *stand) func() {
			return s.github.Break(simulator.Everything, simulator.Times(1, http.StatusNotImplemented))
		},
		"github/always": func(s *stand) func() {
			return s.github.Break(simulator.Everything, simulator.Always(http.StatusServiceUnavailable))
		},
		"github/never answers": func(s *stand) func() { return s.github.Break(simulator.Everything, simulator.Never()) },
		"github/done and an error": func(s *stand) func() {
			return s.github.Break(simulator.Everything, simulator.Done(1, http.StatusNotImplemented))
		},
		"github/endless": func(s *stand) func() { return s.github.Break(simulator.Everything, simulator.Endless()) },
	} {
		// It fails as the job begins, and in the middle, when a controller takes the job up.
		for when, takes := range map[string]func(c *controlled, r state.Runner){"from its start": nil, "in another controller": (*controlled).lead,
			"in one that looks for it": func(c *controlled, _ state.Runner) { c.keep() }} {
			t.Run(name+"/"+when, func(t *testing.T) {
				play(t, nil, func(s *stand) {
					of := s.set("linux")
					run := s.queue(of, 30*time.Minute)
					c := s.control(of, new(runners.Hold), day)
					id := c.start(runners.Job)
					s.pass(5 * time.Second) // GitHub gives it its job three seconds from now.
					if takes != nil {
						s.pass(5 * time.Minute)
						c.stop()
						r := s.rows()[id]
						c = s.control(of, new(runners.Hold), day)
						mend := fail(s)
						takes(c, r)
						s.pass(10 * time.Minute)
						mend()
					} else {
						mend := fail(s)
						s.pass(10 * time.Minute)
						mend()
					}
					s.pass(2 * time.Hour)
					if got := s.github.Job(run); got.Result != simulator.Succeeded {
						s.Errorf("the job is %+v", got)
					}
					if r := s.rows()[id]; r.ExitCode == nil || *r.ExitCode != 0 || r.StopReason != "" || r.FirstBusyAt.IsZero() {
						s.Errorf("the store has %+v", r)
					}
					s.quiet(simulator.CallRepeated)
				})
			})
		}
	}
}

// TestAJobEndsAtItsTime, which is written as its runner is registered: neither another
// controller nor another limit moves it.
func TestAJobEndsAtItsTime(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		restarts bool
		stop     enginetest.Fault
		late     time.Duration
	}{
		"in one controller":                 {false, enginetest.Times(2, engine.ErrUnavailable), time.Minute},
		"in two":                            {true, enginetest.Times(2, engine.ErrUnavailable), time.Minute},
		"with an engine that never answers": {false, enginetest.Never(), 11 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				of := s.set("linux")
				s.queue(of, 20*time.Hour)
				c := s.control(of, new(runners.Hold), 8*time.Hour)
				id := c.start(runners.Job)
				s.pass(7*time.Hour + 30*time.Minute)
				if tc.restarts {
					c.stop()
					s.store = s.store.Restart()
					c = s.control(of, new(runners.Hold), 2*time.Hour)
					c.lead(s.rows()[id])
				}
				s.pass(29 * time.Minute)
				if r := s.rows()[id]; r.State != state.RunnerRegistered {
					s.Errorf("a minute before its time it is %s", r.State)
				}
				mend := s.engine.Break(enginetest.Stop, tc.stop)
				s.pass(time.Minute + tc.late/2)
				mend()
				s.pass(tc.late / 2)
				r := s.rows()[id]
				if r.ExitCode == nil || *r.ExitCode != stopped || r.StopReason != "job_timeout" {
					s.Errorf("the store has %+v", r)
				}
				if late := r.FinishedAt.Sub(r.RegisteredAt) - 8*time.Hour; late < 0 || late > tc.late {
					s.Errorf("it ended %s after its time", late)
				}
				s.pass(time.Hour)
				s.quiet()
			})
		})
	}
}

// TestARunnerWhoseContainerIsTakenAway has ended, and nobody knows how: a job may have been
// in it.
func TestARunnerWhoseContainerIsTakenAway(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.queue(of, day)
		c := s.control(of, new(runners.Hold), day)
		id := c.start(runners.Job)
		s.pass(time.Minute)
		s.github.Break(simulator.RemoveRunner, simulator.Limited(1, 5*time.Minute))
		s.must(s.maker.Remove(s.Context(), "one", s.rows()[id].Name))
		s.pass(time.Minute)
		if _, at := c.Next(); time.Until(at) != 4*time.Minute {
			s.Errorf("GitHub asked to wait, and the next runner starts %s from now", time.Until(at))
		}
		s.pass(5 * time.Minute)
		// GitHub keeps it for its job until it takes it for lost.
		if r := s.rows()[id]; r.State != state.RunnerRemoved || r.ExitCode != nil || !r.AbsentFromAssignedJobsSince.IsZero() || !r.AbsentAtGitHubSince.IsZero() {
			s.Errorf("the store has %+v", r)
		}
		s.pass(time.Hour)
		// The limit, and then after 5, 6, 8 and 13 minutes: it waits longer each time.
		if n := s.calls(simulator.RemoveRunner); n != 5 {
			s.Errorf("GitHub was asked %d times to remove it", n)
		}
		s.quiet()
	})
}

// TestWhatGotNoCredentialIsTakenAway by a later controller, on the machine and at GitHub.
func TestWhatGotNoCredentialIsTakenAway(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		c := s.control(of, new(runners.Hold), day)
		s.github.Break(simulator.JIT, simulator.Cut(1)) // It is made, and its answer is lost with the controller.
		s.engine.Break(enginetest.Remove, enginetest.Always(engine.ErrUnavailable))
		id := c.start(runners.Job)
		s.pass(time.Second)
		c.stop()
		s.engine.Break(enginetest.Remove, enginetest.Times(1, engine.ErrUnavailable))
		r := s.rows()[id]
		if r.State == state.RunnerRemoved || len(s.engine.Left()) < 4 {
			s.Fatalf("it is %s, and the machine has %d things", r.State, len(s.engine.Left()))
		}
		s.control(of, new(runners.Hold), day).lead(r)
		s.pass(time.Minute)
		if len(s.states) != 0 {
			s.Error("it got a credential")
		}
		s.quiet()
	})
}

// TestWhatTheEngineRefusesIsAskedAgain until it is done, and told once.
func TestWhatTheEngineRefusesIsAskedAgain(t *testing.T) {
	t.Parallel()
	for name, fault := range map[string]enginetest.Fault{"it fails": enginetest.Always(engine.ErrUnavailable), "it never answers": enginetest.Never()} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				c := s.control(s.set("linux"), new(runners.Hold), day)
				mend := s.engine.Break(enginetest.Owned, fault)
				id := c.start(runners.Probe)
				s.pass(time.Hour)
				if n := strings.Count(s.logged(), "remove it from the machine"); n != 1 {
					s.Errorf("it is told %d times:\n%s", n, s.logged())
				}
				if r := s.rows()[id]; r.State != state.RunnerFinished {
					s.Errorf("with its containers there it is %s", r.State)
				}
				mend()
				s.pass(time.Minute)
				s.quiet()
			})
		})
	}
}

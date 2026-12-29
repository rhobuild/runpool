// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// aged is how long a controller of these tests has led when a runner is scaled down.
const aged = 3 * time.Minute

// TestNoRunnerEndsOnGitHubsWordAlone: GitHub lets a runner go that has just begun a job,
// and the runner says so a moment later.
func TestNoRunnerEndsOnGitHubsWordAlone(t *testing.T) {
	t.Parallel()
	play(t, func(b *simulator.Behavior) { b.RemovesBusy = true }, func(s *stand) {
		s.lag = 4 * time.Second
		of := s.set("linux")
		c := s.control(of, new(runners.Hold), day)
		id := c.start(runners.Job)
		s.pass(aged)
		run := s.queue(of, 10*time.Minute)
		s.pass(time.Second)
		c.ScaleDown(id)
		s.pass(time.Hour)
		if got := s.github.Job(run); s.calls(simulator.RemoveRunner) != 1 || got.Result != simulator.Succeeded {
			s.Errorf("GitHub was asked %d times to let it go, and the job is %+v", s.calls(simulator.RemoveRunner), got)
		}
		if r := s.rows()[id]; r.ExitCode == nil || *r.ExitCode != 0 || r.StopReason != "" {
			s.Errorf("the store has %+v", r)
		}
		s.quiet(simulator.RunnerIdle)
	})
}

// TestAJobIsHeardAfterItsEngineWasAway: GitHub let its runner go, and the engine was not there
// to say that it has a job, nor to stop it.
func TestAJobIsHeardAfterItsEngineWasAway(t *testing.T) {
	t.Parallel()
	play(t, func(b *simulator.Behavior) { b.RemovesBusy = true }, func(s *stand) {
		s.lag = 2 * time.Second
		of := s.set("linux")
		c := s.control(of, new(runners.Hold), day)
		id := c.start(runners.Job)
		s.pass(aged)
		run := s.queue(of, 10*time.Minute)
		s.pass(time.Second)
		c.ScaleDown(id)
		up := s.engine.Down(true)
		s.pass(7 * time.Second) // It is to be stopped after five.
		up()
		s.pass(time.Hour)
		if got := s.github.Job(run); got.Result != simulator.Succeeded {
			s.Errorf("the job is %+v", got)
		}
		if r := s.rows()[id]; r.ExitCode == nil || *r.ExitCode != 0 || r.StopReason != "" {
			s.Errorf("the store has %+v", r)
		}
		s.quiet(simulator.RunnerIdle)
	})
}

// TestAPlaceIsFreeWhileGitHubIsAsked to let a runner go that ends meanwhile.
func TestAPlaceIsFreeWhileGitHubIsAsked(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		c := s.control(s.set("linux"), new(runners.Hold), day)
		id := c.start(runners.Job)
		s.pass(aged)
		s.far = 25 * time.Second // This way to GitHub does not hear that a call is over.
		c.ScaleDown(id)
		s.pass(time.Second)
		s.must(s.maker.Remove(s.Context(), "one", s.rows()[id].Name))
		s.pass(time.Second)
		if r := s.rows()[id]; r.State != state.RunnerRemoved {
			s.Errorf("its containers are no more, and it is %s", r.State)
		}
		s.pass(time.Hour)
		s.quiet(simulator.RunnerIdle)
	})
}

// TestAnIdleRunnerIsScaledDown once GitHub lets it go, and is stopped when it does not end
// by itself in five seconds.
func TestAnIdleRunnerIsScaledDown(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]struct {
		stays time.Duration
		code  int
		after time.Duration
	}{"it ends by itself": {0, 0, 0}, "it goes on": {day, stopped, 5 * time.Second}} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.stays = want.stays
				of := s.set("linux")
				c := s.control(of, new(runners.Hold), day)
				c.isRefused(30 * time.Second)
				s.vain(of)
				s.pass(30 * time.Second)
				id := c.start(runners.Job)
				s.pass(aged)
				c.ScaleDown(id)
				s.pass(want.after - time.Second)
				if r := s.rows()[id]; want.stays > 0 && r.State != state.RunnerRegistered {
					s.Errorf("a second before its time it is %s", r.State)
				}
				s.pass(2 * time.Second)
				if end := s.end(id); end.ExitCode == nil || *end.ExitCode != want.code || end.StopReason != "scaled_down" || !end.NoJob {
					s.Errorf("it finished with %+v", end)
				}
				if why := s.knows(of).Set.RunnerError; why != "" { // It was ready for a job.
					s.Errorf("the set still says of its runners: %s", why)
				}
				if _, at := c.Next(); time.Until(at) > 0 {
					s.Errorf("the next start waits until %s", at)
				}
				s.pass(time.Minute)
				c.isRefused(30 * time.Second) // Whoever was scaled down had started well.
				s.pass(time.Minute)
				s.quiet(simulator.RunnerIdle)
			})
		})
	}
}

// TestARunnerStaysWhenGitHubDoesNotLetItGo, because it has a job or for any failure.
func TestARunnerStaysWhenGitHubDoesNotLetItGo(t *testing.T) {
	t.Parallel()
	for name, fault := range map[string]*simulator.Fault{
		"it has a job": nil,
		"a refusal":    new(simulator.Times(1, http.StatusNotImplemented)),
		"no answer":    new(simulator.Never()),
		"a limit":      new(simulator.Limited(1, 14*time.Minute)),
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.lag = time.Minute
				of := s.set("linux")
				c := s.control(of, new(runners.Hold), day)
				id := c.start(runners.Job)
				s.pass(aged)
				mend := func() {}
				if fault != nil {
					mend = s.github.Break(simulator.RemoveRunner, *fault)
				} else {
					s.queue(of, 10*time.Minute)
				}
				c.ScaleDown(id)
				s.pass(45 * time.Second)
				if r := s.rows()[id]; s.calls(simulator.RemoveRunner) != 1 || r.State != state.RunnerRegistered {
					s.Errorf("GitHub was asked %d times, and it is %s", s.calls(simulator.RemoveRunner), r.State)
				}
				if told := strings.Contains(s.logged(), "let it go"); told != (fault != nil) {
					s.Errorf("the log has %q", s.logged())
				}
				mend()
				if fault != nil { // It is asked again when the count names it again.
					_, at := c.Next()
					if waits := time.Until(at) > 0; waits != (name == "a limit") {
						s.Errorf("the next runner starts at %s", at)
					} else if waits {
						c.ScaleDown(id)
						s.pass(time.Until(at) - time.Second)
						if n := s.calls(simulator.RemoveRunner); n != 1 {
							s.Errorf("GitHub was asked %d times before the end of its limit", n)
						}
						s.pass(time.Second)
					}
					c.ScaleDown(id)
				}
				s.pass(time.Hour)
				if end := s.end(id); fault != nil && end.StopReason != "scaled_down" || fault == nil && end.StopReason != "" {
					s.Errorf("it finished with %+v", end)
				}
				s.quiet(simulator.RunnerIdle)
			})
		})
	}
}

// vain is of a set whose last runner took no job.
func (s *stand) vain(of set) {
	s.must(s.store.Update(s.Context(), func(tx *state.Tx) error { return tx.SetRunnerError(of.id, "GitHub answers 500", time.Hour) }))
}

// TestARunnerThatIsNotRegisteredIsScaledDownUnasked: it has no job to lose, and GitHub does not
// know of it.
func TestARunnerThatIsNotRegisteredIsScaledDownUnasked(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		c := s.control(of, new(runners.Hold), day)
		before := len(s.github.Calls())
		s.slow = 10 * time.Second
		s.vain(of)
		id := c.start(runners.Job)
		s.pass(time.Second)
		c.ScaleDown(id)
		s.pass(time.Minute)
		if s.knows(of).Set.RunnerError == "" {
			s.Error("it showed nothing, and why the last one took no job is gone")
		}
		if asked := s.github.Calls()[before:]; len(asked) != 0 || s.engine.Calls(enginetest.Input) != 1 {
			s.Errorf("GitHub was asked %v, and %d lines were given", asked, s.engine.Calls(enginetest.Input))
		}
		if end := s.end(id); end.StopReason != "scaled_down" || !end.NoJob {
			s.Errorf("it finished with %+v", end)
		}
		s.quiet()
	})
}

// TestARunnerIsScaledDownWhileGitHubIsAskedForIt: its credential comes too late to be given.
func TestARunnerIsScaledDownWhileGitHubIsAskedForIt(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		c := s.control(s.set("linux"), new(runners.Hold), day)
		s.far = 2 * time.Second
		id := c.start(runners.Job)
		s.pass(time.Second)
		c.ScaleDown(id)
		s.pass(time.Minute)
		if n := s.calls(simulator.JIT); n != 1 || len(s.states) != 0 || s.end(id).StopReason != "scaled_down" {
			s.Errorf("GitHub was asked for %d, %d credentials arrived, and it finished with %+v", n, len(s.states), s.end(id))
		}
		s.quiet()
	})
}

// TestAControllerThatJustBeganScalesDownNobody who is registered: one with a job says so each
// minute, and it has not heard for so long.
func TestAControllerThatJustBeganScalesDownNobody(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		c := s.control(of, new(runners.Hold), day)
		id := c.start(runners.Job)
		s.pass(aged)
		c.stop()
		c = s.control(of, new(runners.Hold), day)
		c.lead(s.rows()[id])
		s.pass(69 * time.Second)
		c.ScaleDown(id)
		s.pass(0)
		if n := s.calls(simulator.RemoveRunner); n != 0 {
			s.Errorf("GitHub was asked %d times to let it go", n)
		}
		s.pass(time.Second)
		c.ScaleDown(id)
		s.pass(time.Minute)
		if r, there := s.rows()[id]; !there || r.State != state.RunnerRemoved || r.StopReason != "scaled_down" || !r.AbsentFromAssignedJobsSince.IsZero() {
			s.Errorf("the store has %+v", r) // It was not heard from its start on, so it may have had a job.
		}
		s.quiet(simulator.RunnerIdle)
	})
}

// TestARunnerThatHadAJobIsNotScaledDown by the next controller, which knows it from the row
// also when the machine does not let it hear the runner.
func TestARunnerThatHadAJobIsNotScaledDown(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.queue(of, 10*time.Minute)
		c := s.control(of, new(runners.Hold), day)
		id := c.start(runners.Job)
		s.pass(time.Minute)
		c.stop()
		c = s.control(of, new(runners.Hold), day)
		mend := s.engine.Break(enginetest.Output, enginetest.Never())
		c.lead(s.rows()[id])
		s.pass(aged)
		c.ScaleDown(id)
		s.pass(time.Second)
		if n := s.calls(simulator.RemoveRunner); n != 0 {
			s.Errorf("GitHub was asked %d times to let it go", n)
		}
		mend()
		s.pass(time.Hour)
		s.quiet()
	})
}

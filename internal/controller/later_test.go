// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// TestAStartThatWasLeftAsksGitHubForNothing: a controller ends in the middle of it, or once it
// failed. The next one takes the runner away, makes it no second time and counts no failure.
func TestAStartThatWasLeftAsksGitHubForNothing(t *testing.T) {
	t.Parallel()
	for name, was := range map[string]state.RunnerState{"in the middle": state.RunnerCreating, "once it failed": state.RunnerFinished} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				of := s.set("linux")
				before := len(s.github.Calls())
				c := s.control(of, new(runners.Hold), day)
				s.slow = 10 * time.Second
				if was == state.RunnerFinished {
					s.engine.Break(enginetest.Start, enginetest.Done(1, engine.ErrUnavailable))
				}
				mend := s.engine.Break(enginetest.Remove, enginetest.Always(engine.ErrUnavailable))
				id := c.start(runners.Job)
				s.pass(time.Second)
				c.stop()
				mend()
				r, told := s.rows()[id], s.logged()
				if r.State != was {
					s.Fatalf("it is %s", r.State)
				}
				_, wait := c.Next()
				c = s.control(of, new(runners.Hold), day)
				c.lead(r)
				s.pass(time.Minute)
				if asked := s.github.Calls()[before:]; len(asked) != 0 || s.logged() != told {
					s.Errorf("GitHub was asked %v, and the log has %q", asked, s.logged())
				}
				if purpose, at := c.Next(); purpose != runners.Job || at.Sub(wait).Abs() > time.Millisecond {
					s.Errorf("the next one is for a %s at %s; want a job at %s", purpose, at, wait)
				}
				s.quiet()
			})
		})
	}
}

// TestAJobThatEndedInItsTime ended by itself, although its time was over before a controller
// saw it. What each later controller finds of it is no trouble.
func TestAJobThatEndedInItsTime(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.queue(of, 10*time.Minute)
		c := s.control(of, new(runners.Hold), time.Hour)
		id := c.start(runners.Job)
		s.pass(5 * time.Minute)
		c.stop()
		s.pass(2 * time.Hour)
		mend := s.engine.Break(enginetest.Remove, enginetest.Never())
		for _, was := range []state.RunnerState{state.RunnerRegistered, state.RunnerFinished, state.RunnerRemoved} {
			r := s.rows()[id]
			if r.State != was {
				s.Errorf("it is %s and not %s", r.State, was)
			}
			c = s.control(of, new(runners.Hold), time.Hour)
			c.lead(r)
			s.pass(20 * time.Second) // The first ends before the machine has answered.
			c.stop()
			mend()
		}
		if s.logged() != "" {
			s.Errorf("the log has %q", s.logged())
		}
		if r := s.rows()[id]; r.ExitCode == nil || *r.ExitCode != 0 || r.StopReason != "" {
			s.Errorf("the store has %+v", r)
		}
		s.quiet()
	})
}

// TestAStopIsNoTrouble, also while GitHub is asked for a runner.
func TestAStopIsNoTrouble(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		c := s.control(s.set("linux"), new(runners.Hold), day)
		s.far = 2 * time.Second
		c.start(runners.Job)
		s.pass(time.Second)
		c.stop()
		if s.logged() != "" {
			s.Errorf("the log has %q", s.logged())
		}
	})
}

// TestARunnerThatTheStoreDoesNotHave is taken away all the same, and is not led for ever.
func TestARunnerThatTheStoreDoesNotHave(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		c := s.control(s.set("linux"), new(runners.Hold), day)
		over := make(chan struct{})
		go func() {
			c.Lead(c.ctx, c.writing, runners.Runner{ID: 99, Name: "runner-99", Purpose: runners.Job, State: runners.Finished})
			close(over)
		}()
		s.pass(time.Minute)
		select {
		case <-over:
		default:
			s.Error("it is still led")
			c.end()
		}
	})
}

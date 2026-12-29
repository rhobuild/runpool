// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/runners"
)

// try is one start of a runner: when, counted from the first, and for what.
type try struct {
	at time.Duration
	is runners.Purpose
}

// tries starts a runner each time that its set may, until a time is over, and at most 20.
func (c *controlled) tries(since time.Time, until time.Duration) (all []try) {
	for len(all) < 20 {
		purpose, at := c.Next()
		if wait := time.Until(at); wait > 0 {
			c.s.pass(wait)
		}
		if time.Since(since) >= until {
			return all
		}
		all = append(all, try{time.Since(since), purpose})
		c.start(purpose)
		c.s.pass(0)
	}
	return all
}

// isRefused has GitHub refuse a runner, after which its set waits.
func (c *controlled) isRefused(waits time.Duration) {
	c.s.Helper()
	defer c.s.github.Break(simulator.JIT, simulator.Times(1, http.StatusNotImplemented))()
	c.start(runners.Job)
	c.s.pass(0)
	if purpose, at := c.Next(); purpose != runners.Job || time.Until(at) != waits {
		c.s.Errorf("after a refusal the next one is for a %s, %s from now; want a job after %s", purpose, time.Until(at), waits)
	}
}

// TestAStartThatFailsWaitsLonger each time, also in another controller, and from the third
// on the next one is a probe, which gets no credential. A good one ends the wait.
func TestAStartThatFailsWaitsLonger(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		mend := s.engine.Break(enginetest.Create, enginetest.Always(engine.ErrUnavailable))
		c, began := s.control(of, new(runners.Hold), day), time.Now()
		all := c.tries(began, 5*time.Minute)
		c.stop()
		s.store = s.store.Restart()
		c = s.control(of, new(runners.Hold), day)
		all = append(all, c.tries(began, time.Hour)...)
		job, probe, m := runners.Job, runners.Probe, time.Minute
		want := []try{{0, job}, {m / 2, job}, {3 * m / 2, job}, {7 * m / 2, probe}, {17 * m / 2, probe}, {37 * m / 2, probe},
			{57 * m / 2, probe}, {77 * m / 2, probe}, {97 * m / 2, probe}, {117 * m / 2, probe}}
		if !slices.Equal(all, want) {
			s.Errorf("it was tried %v; want %v", all, want)
		}
		if n := s.calls(simulator.JIT); n != 0 {
			s.Errorf("GitHub was asked for %d runners", n)
		}
		mend()
		if purpose, _ := c.Next(); purpose != probe {
			s.Errorf("the next one is for a %s", purpose)
		}
		c.start(probe)
		s.pass(time.Second)
		for _, one := range []*controlled{c, s.control(of, new(runners.Hold), day)} {
			if purpose, at := one.Next(); purpose != job || time.Until(at) > 0 || s.calls(simulator.JIT) != 0 {
				s.Errorf("after a good probe the next one is for a %s, at %s, and GitHub was asked for %d", purpose, at, s.calls(simulator.JIT))
			}
		}
		s.quiet()
	})
}

// TestALimitOfGitHubHoldsItsCredential, for as long as GitHub says and within a minute and
// an hour. No failure is counted for it, and the sets of another credential go on.
func TestALimitOfGitHubHoldsItsCredential(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ asks, holds time.Duration }{
		"for 14 minutes": {14 * time.Minute, 14 * time.Minute}, "with no time": {0, time.Minute},
		"for a second": {time.Second, time.Minute}, "for a day": {day, time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				hold := new(runners.Hold)
				first, second := s.control(s.set("linux"), hold, day), s.control(s.set("other"), hold, day)
				third := s.control(s.set("third"), new(runners.Hold), day)
				s.github.Break(simulator.JIT, simulator.Limited(1, tc.asks))
				first.start(runners.Job)
				s.pass(time.Second)
				second.start(runners.Job) // It was on its way when GitHub asked to wait.
				s.pass(tc.holds - 2*time.Second)
				if n := s.calls(simulator.JIT) + s.calls(simulator.FindRunner); n != 1 {
					s.Errorf("GitHub was asked %d times", n)
				}
				for _, c := range []*controlled{first, second} {
					if purpose, at := c.Next(); purpose != runners.Job || time.Until(at) != time.Second {
						s.Errorf("the next one is for a %s, %s from now; want a job after the second that is left", purpose, time.Until(at))
					}
				}
				if _, at := third.Next(); time.Until(at) > 0 {
					s.Errorf("the set of another credential waits until %s", at)
				}
				s.pass(time.Second)
				for _, c := range []*controlled{first, second, third} {
					c.isRefused(30 * time.Second) // It is asked, and nothing was counted before.
				}
				s.pass(time.Minute)
				s.quiet()
			})
		})
	}
}

// TestARefusedRunnerAsksForNoProbe, which would pass and say nothing of GitHub. The set
// waits longer each time, and what the machine started is removed.
func TestARefusedRunnerAsksForNoProbe(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		c := s.control(of, new(runners.Hold), day)
		s.github.Break(simulator.JIT, simulator.Times(3, http.StatusNotImplemented))
		all := c.tries(time.Now(), 3*time.Minute)
		want := []try{{0, runners.Job}, {30 * time.Second, runners.Job}, {90 * time.Second, runners.Job}}
		if !slices.Equal(all, want) {
			s.Errorf("it was tried %v; want %v", all, want)
		}
		run := s.queue(of, time.Minute)
		purpose, _ := c.Next()
		c.start(purpose)
		s.pass(5 * time.Minute)
		if got := s.github.Job(run); got.Result != simulator.Succeeded {
			s.Errorf("the fourth, for a %s, left the job as %+v", purpose, got)
		}
		c.isRefused(30 * time.Second) // A job ran since, so it is the first in a row.
		s.pass(time.Minute)
		s.quiet()
	})
}

// TestAProgramThatStartsNoRunnerWaitsLonger: the machine starts it and GitHub gives it a
// credential, so nothing else keeps its set from starting one after the other.
func TestAProgramThatStartsNoRunnerWaitsLonger(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.broken = true
		c := s.control(s.set("linux"), new(runners.Hold), day)
		all := c.tries(time.Now(), 3*time.Minute)
		want := []try{{0, runners.Job}, {30 * time.Second, runners.Job}, {90 * time.Second, runners.Job}}
		if !slices.Equal(all, want) {
			s.Errorf("it was tried %v; want %v", all, want)
		}
		s.quiet()
	})
}

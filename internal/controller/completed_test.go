// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"errors"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// completes keeps that GitHub completed the job of a runner, as whoever reads its messages does.
func (s *stand) completes(scaleSetID int64, runner string) error {
	return s.store.Update(s.Context(), func(tx *state.Tx) error {
		return tx.RecordJobCompleted(scaleSetID, runner, state.Job{Name: "test", Result: simulator.Failed})
	})
}

// outlived starts a runner of a controller that looks for whom nobody leads, and completes its
// job, which the runner outlives by some time.
func (s *stand) outlived(by, lasts time.Duration) (c *controlled, r state.Runner) {
	s.Helper()
	s.stays = by
	of := s.set("linux")
	s.queue(of, 10*time.Minute)
	c = s.control(of, new(runners.Hold), lasts)
	c.keep()
	id := c.start(runners.Job)
	s.pass(11 * time.Minute)
	s.must(s.completes(of.id, "runner-1"))
	return c, s.rows()[id]
}

// restarts ends a controller, and gives the next one after some time.
func (c *controlled) restarts(after time.Duration) *controlled {
	c.stop()
	c.s.store = c.s.store.Restart()
	c.s.pass(after)
	next := c.s.control(c.of, new(runners.Hold), day)
	next.keep()
	return next
}

// TestARunnerThatOutlivesItsJobIsStopped ten minutes after GitHub completed the job, whatever
// happens meanwhile, and nobody else is.
func TestARunnerThatOutlivesItsJobIsStopped(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		lag       time.Duration
		meanwhile func(s *stand, c *controlled, r state.Runner) // for nine minutes and a half
	}{
		"in one controller": {0, func(s *stand, _ *controlled, _ state.Runner) { s.pass(9*time.Minute + 30*time.Second) }},
		"in two": {0, func(s *stand, c *controlled, _ state.Runner) {
			s.pass(8*time.Minute + 30*time.Second)
			c.restarts(time.Minute) // Its next look comes when the time is over.
		}},
		"the message comes twice": {0, func(s *stand, _ *controlled, r state.Runner) {
			s.pass(5 * time.Minute)
			s.must(s.completes(r.ScaleSetID, r.Name))
			s.pass(4*time.Minute + 30*time.Second)
		}},
		"it never said that it had a job": {day, func(s *stand, c *controlled, r state.Runner) {
			s.pass(2 * time.Minute)
			c.ScaleDown(r.ID)
			s.pass(7*time.Minute + 30*time.Second)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.room, s.lag = 2, tc.lag
				c, r := s.outlived(day, day)
				s.stays = 0
				run := s.queue(c.of, time.Hour)
				other := c.start(runners.Job)
				tc.meanwhile(s, c, r)
				s.pass(20 * time.Second)
				if r := s.rows()[r.ID]; r.State != state.RunnerRegistered {
					s.Errorf("ten seconds before its time it is %s", r.State)
				}
				s.pass(20 * time.Second)
				if end := s.end(r.ID); end.ExitCode == nil || *end.ExitCode != stopped || end.StopReason != "job_completed" || end.NoJob {
					s.Errorf("ten seconds after its time it finished with %+v", end)
				}
				if r := s.rows()[other]; r.State != state.RunnerRegistered {
					s.Errorf("the other runner is %s", r.State)
				}
				s.pass(2 * time.Hour)
				if got := s.github.Job(run); got.Result != simulator.Succeeded {
					s.Errorf("the job of the other runner is %+v", got)
				}
			})
		})
	}
}

// TestACompletedJobWaitsForTheEngine: its runner is stopped as soon as Docker does it, however
// often the row is read until then.
func TestACompletedJobWaitsForTheEngine(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		_, r := s.outlived(day, day)
		mend := s.engine.Break(enginetest.Stop, enginetest.Always(engine.ErrUnavailable))
		s.pass(20 * time.Minute)
		if r := s.rows()[r.ID]; r.State != state.RunnerRegistered {
			s.Errorf("while Docker stops nobody it is %s", r.State)
		}
		mend()
		s.pass(10 * time.Second)
		if end := s.end(r.ID); end.StopReason != "job_completed" {
			s.Errorf("it finished with %+v", end)
		}
		s.quiet()
	})
}

// TestACompletedJobOfASetThatNobodyLeads is left as it is, and keeps nobody else waiting.
func TestACompletedJobOfASetThatNobodyLeads(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.room = 2
		c, r := s.outlived(day, day)
		c.stop()
		other := s.control(s.set("other"), new(runners.Hold), day)
		row, err := s.write("runner-2", runners.Job, other.of)
		s.must(err)
		other.keep()
		s.pass(time.Hour)
		if r := s.rows()[r.ID]; r.State != state.RunnerRegistered {
			s.Errorf("the one whose job is completed is %s", r.State)
		}
		if _, there := s.rows()[row.ID]; there {
			s.Error("the row that nobody started is still open")
		}
	})
}

// TestTheFirstOfTwoTimesEndsARunner: that of its limit, and ten minutes after GitHub completed
// its job. The one that came first says why, also when the stop lasts until the other.
func TestTheFirstOfTwoTimesEndsARunner(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		lasts  time.Duration
		reason string
		after  time.Duration
	}{
		"its limit":                {16 * time.Minute, "job_timeout", 5 * time.Minute},
		"its job was completed":    {21*time.Minute + 5*time.Second, "job_completed", 10 * time.Minute},
		"its limit, a while later": {20*time.Minute + 55*time.Second, "job_timeout", 10*time.Minute - 5*time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				_, r := s.outlived(day, tc.lasts)
				s.engine.Break(enginetest.Stop, enginetest.Times(2, engine.ErrUnavailable))
				s.pass(tc.after - 2*time.Second)
				if n := s.engine.Calls(enginetest.Stop); n != 0 {
					s.Errorf("it was stopped %d times before its time", n)
				}
				s.pass(15 * time.Second)
				if end := s.end(r.ID); end.StopReason != tc.reason {
					s.Errorf("it finished with %+v; want %s", end, tc.reason)
				}
			})
		})
	}
}

// TestARunnerThatEndsAfterItsJobWasCompleted ended by itself, also when nobody saw it and its time
// is over by now. A message that comes once more changes nothing.
func TestARunnerThatEndsAfterItsJobWasCompleted(t *testing.T) {
	t.Parallel()
	for name, away := range map[string]time.Duration{"with its controller": 0, "with none": 30 * time.Minute} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				c, r := s.outlived(5*time.Minute, day)
				if away > 0 {
					c.restarts(away)
				}
				s.pass(6 * time.Minute)
				s.must(s.completes(r.ScaleSetID, r.Name))
				s.pass(time.Hour)
				if end := s.end(r.ID); end.ExitCode == nil || *end.ExitCode != 0 || end.StopReason != "" || end.NoJob {
					s.Errorf("it finished with %+v", end)
				}
				if n := s.engine.Calls(enginetest.Stop); away == 0 && n != 0 {
					s.Errorf("it was stopped %d times", n)
				}
				s.quiet()
			})
		})
	}
}

// TestARunnerThatIsScaledDownAsItsJobCompletes says so, also when GitHub's message comes while it
// is being stopped.
func TestARunnerThatIsScaledDownAsItsJobCompletes(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.lag, s.stays = day, day
		of := s.set("linux")
		s.queue(of, 10*time.Minute)
		c := s.control(of, new(runners.Hold), day)
		c.keep()
		id := c.start(runners.Job)
		s.pass(11 * time.Minute)
		mend := s.engine.Break(enginetest.Stop, enginetest.Always(engine.ErrUnavailable))
		c.ScaleDown(id)
		s.pass(10 * time.Second)
		s.must(s.completes(of.id, "runner-1"))
		s.pass(2 * time.Minute)
		mend()
		s.pass(10 * time.Second)
		if end := s.end(id); end.ExitCode == nil || *end.ExitCode != stopped || end.StopReason != "scaled_down" || end.NoJob {
			s.Errorf("it finished with %+v", end)
		}
		s.quiet()
	})
}

// TestTheNextJobWaitsForNoCompletedOne: it begins at once in another place, and the one of the
// runner that goes on is free when that one is removed.
func TestTheNextJobWaitsForNoCompletedOne(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.room = 2
		c, first := s.outlived(day, day)
		s.stays = 0
		run := s.queue(c.of, 20*time.Minute)
		var all []runners.Runner
		for _, r := range s.rows() {
			all = append(all, runnerOf(r))
		}
		if tally := runners.Count(time.Now(), runners.Number{AssignedJobs: 1, CountedAt: time.Now()}, all); tally.Needed != 1 {
			s.Fatalf("the count is %+v", tally)
		}
		c.start(runners.Job)
		s.pass(time.Minute)
		if got := s.github.Job(run); got.Runner != "runner-2" || s.rows()[first.ID].State != state.RunnerRegistered {
			s.Errorf("the job is %+v, and the first runner is %s", got, s.rows()[first.ID].State)
		}
		if _, err := s.write("runner-3", runners.Probe, c.of); !errors.Is(err, state.ErrNoRoom) {
			s.Errorf("with both places taken the store says %v", err)
		}
		s.pass(10 * time.Minute)
		if _, err := s.write("runner-3", runners.Probe, c.of); err != nil {
			s.Errorf("once the first is removed the store says %v", err)
		}
	})
}

// TestAJobThatWasTakenBackStopsNobody: its message names no runner.
func TestAJobThatWasTakenBackStopsNobody(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		run := s.queue(of, time.Hour)
		c := s.control(of, new(runners.Hold), day)
		c.keep()
		c.start(runners.Job)
		s.pass(time.Minute)
		if err := s.completes(of.id, ""); !errors.Is(err, state.ErrNotFound) {
			s.Errorf("the store says %v", err)
		}
		s.pass(2 * time.Hour)
		if got := s.github.Job(run); got.Result != simulator.Succeeded {
			s.Errorf("the job is %+v", got)
		}
		s.quiet()
	})
}

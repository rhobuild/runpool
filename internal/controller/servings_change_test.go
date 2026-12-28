// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
)

// TestALabelIsNeverWithoutASession: another label makes another set, and the one of before is heard
// until that one is.
func TestALabelIsNeverWithoutASession(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		first := s.begin(sized("linux", 1, "gpu")).keep()
		s.pass(5 * time.Minute)
		first.leave()
		b := s.begin(sized("linux", 1, "gpu", "large")).keep()
		s.pass(time.Second)
		run, both := s.runs(time.Minute, "gpu"), 0
		for range 600 {
			switch n := len(s.sessions()); n {
			case 0:
				s.Fatal("nobody hears of the jobs of the label")
			case 2:
				both++
			}
			s.pass(time.Second)
		}
		if rows := s.sets(); len(rows) != 1 || len(rows[0].Labels) != 3 || len(s.sessions()) != 1 || s.calls(simulator.Delete) != 1 || both == 0 {
			s.Errorf("the sets are %+v, with the sessions %v, and both had one for %ds", rows, s.sessions(), both)
		}
		if !s.succeeded(run) {
			s.Errorf("its job is %+v", s.github.Job(run))
		}
		b.leave()
		s.quiet()
	})
}

// TestASetThatTakesNoJobsReplacesNone: a label goes to a profile that has no image yet, or that can
// never run here. Whoever had it serves its jobs until the new one can.
func TestASetThatTakesNoJobsReplacesNone(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		places int64 // of the new profile, on a machine that has one
		image  bool
	}{"no image": {places: 1}, "a size that never fits": {places: 2, image: true}} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				first := s.begin(sized("linux", 1, "gpu"), sized("java", 1)).keep()
				s.pass(5 * time.Minute)
				first.leave()
				b := s.begin(sized("linux", 1), sized("java", tc.places, "gpu"))
				if !tc.image {
					b.missing.Store("java", true)
				}
				b.keep()
				s.pass(20 * time.Minute)
				former := s.runs(time.Minute, "gpu")
				s.pass(5 * time.Minute)
				if !s.succeeded(former) {
					s.Errorf("until the new profile can run the job of the label is %+v", s.github.Job(former))
				}
				if tc.image { // Another size comes with another controller.
					b.leave()
					b = s.begin(sized("linux", 1), sized("java", 1, "gpu")).keep()
				}
				b.missing.Delete("java")
				s.pass(10 * time.Minute)
				if rows := s.sets(); len(rows) != 2 || len(s.sessions()) != 2 {
					s.Errorf("once it can the sets are %+v, with the sessions %v", rows, s.sessions())
				}
				latter := s.runs(time.Minute, "gpu")
				s.pass(5 * time.Minute)
				if !s.succeeded(latter) {
					s.Errorf("then the job of the label is %+v", s.github.Job(latter))
				}
				b.leave()
				s.quiet(simulator.JobWaits)
			})
		})
	}
}

// TestASetThatGitHubLostKeepsItsRunners, and the set that takes its place has a runner for each of its
// own jobs beside them. A restart changes none of it.
func TestASetThatGitHubLostKeepsItsRunners(t *testing.T) {
	t.Parallel()
	for name, restarts := range map[string]bool{"goes on": false, "restarts": true} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.room = 2
				b := s.begin(sized("linux", 1)).keep()
				s.pass(time.Minute)
				before := s.runs(3*time.Hour, "linux")
				s.pass(5 * time.Minute)
				lost := s.sets()[0]
				s.deletes(b, lost)
				s.github.ExpireQueueToken(lost.Name)
				s.pass(20 * time.Minute)
				if restarts {
					b.leave()
					b = s.begin(sized("linux", 1)).keep()
					s.pass(5 * time.Minute)
				}
				rows := s.sets()
				if len(rows) != 2 || rows[0].State != scalesets.Retiring || rows[0].GitHubID != lost.GitHubID || rows[1].State != scalesets.Serving {
					s.Fatalf("the sets are %+v", rows)
				}
				for range 3 {
					next := s.runs(time.Minute, "linux")
					s.pass(5 * time.Minute)
					if !s.succeeded(next) {
						s.Errorf("beside the job of before the next one is %+v", s.github.Job(next))
					}
				}
				s.pass(3 * time.Hour)
				if rows := s.sets(); len(rows) != 1 || !s.succeeded(before) {
					s.Errorf("after the job of before, which is %+v, the sets are %+v", s.github.Job(before), rows)
				}
				b.leave()
				s.quiet(simulator.JobWaits)
			})
		})
	}
}

// TestASetThatLeavesTheFileEndsItsJobFirst, whenever the controller is killed meanwhile. GitHub gives
// it no other job, though it knows the set until then, and gives that one to the set that comes when
// the profile is back.
func TestASetThatLeavesTheFileEndsItsJobFirst(t *testing.T) {
	t.Parallel()
	for _, after := range []time.Duration{time.Millisecond, 30 * time.Second, 5 * time.Minute, 61 * time.Minute, 62*time.Minute + time.Second, 63 * time.Minute} {
		t.Run(after.String(), func(t *testing.T) {
			play(t, nil, func(s *stand) {
				first := s.begin(sized("linux", 1)).keep()
				s.pass(time.Minute)
				run := s.runs(time.Hour, "linux")
				s.pass(time.Minute)
				first.kill()
				second := s.begin(sized("java", 1)).keep()
				s.pass(after)
				second.kill()
				third := s.begin(sized("java", 1)).keep()
				s.pass(2 * time.Minute)
				next := s.runs(time.Minute, "linux")
				s.pass(80 * time.Minute)
				if rows := s.sets(); len(rows) != 1 || rows[0].Profile != "java" || s.calls(simulator.Delete) != 1 {
					s.Errorf("the sets are %+v", rows)
				}
				if waits := s.github.Job(next); !s.succeeded(run) || !waits.Assigned.IsZero() {
					s.Errorf("its job is %+v, and the one after it %+v", s.github.Job(run), waits)
				}
				third.leave()
				back := s.begin(sized("java", 1), sized("linux", 1)).keep()
				s.pass(5 * time.Minute)
				if rows := s.sets(); len(rows) != 2 || rows[1].State != scalesets.Serving || !s.succeeded(next) {
					s.Errorf("with the profile back the sets are %+v, and the job is %+v", rows, s.github.Job(next))
				}
				back.leave()
				s.quiet(simulator.JobWaits, simulator.CallRepeated) // The next controller knows nothing of the pause of the one before.
			})
		})
	}
}

// TestASetServedAgainAsItsSessionCloses has another one as soon as the first is closed.
func TestASetServedAgainAsItsSessionCloses(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, r := s.begin(sized("linux", 1)), s.serving("linux")
		b.Serve(r)
		s.pass(time.Minute)
		s.far = 2 * time.Second
		b.Close(r)
		s.pass(time.Second) // Meanwhile the pool looks, and finds no runner of it.
		if b.Close(r) {
			s.Error("it is over, and has a session")
		}
		s.until("another session opens", func() bool {
			opens := s.calls(simulator.Open) == 2
			if !opens && b.Serve(r) {
				s.Error("the session that is being closed is taken for one that stays")
			}
			return opens
		})
		run := s.runs(time.Minute, "linux")
		s.pass(3 * time.Minute)
		if !b.Serve(r) || !s.succeeded(run) || s.calls(simulator.Open) != 2 {
			s.Errorf("it is open: %t, its job is %+v, and GitHub was asked for %d sessions", b.Serve(r), s.github.Job(run), s.calls(simulator.Open))
		}
		b.leave()
		s.quiet()
	})
}

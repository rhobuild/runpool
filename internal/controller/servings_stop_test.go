// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// TestWhatNobodyCanAskAboutIsOver, or a set that nobody wants would stay for ever.
func TestWhatNobodyCanAskAboutIsOver(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		first func(s *stand, r *scalesets.Row) // before it is served
		then  func(s *stand, b *begun, r *scalesets.Row)
	}{
		"no id at GitHub":        {first: func(_ *stand, r *scalesets.Row) { r.GitHubID = 0 }},
		"no credential":          {first: func(_ *stand, r *scalesets.Row) { r.Credential = "" }},
		"an unknown credential":  {first: func(_ *stand, r *scalesets.Row) { r.Credential = "gone" }},
		"no such set at GitHub":  {first: func(_ *stand, r *scalesets.Row) { r.GitHubID = 99 }},
		"a set that was deleted": {then: func(s *stand, b *begun, r *scalesets.Row) { s.deletes(b, *r) }},
		"a refused credential": {then: func(s *stand, b *begun, _ *scalesets.Row) {
			put(s.T, b.file, "another")
			s.github.Break(simulator.Everything, simulator.Always(401))
		}},
		"no answer":                 {then: func(s *stand, _ *begun, _ *scalesets.Row) { s.github.Break(simulator.Everything, simulator.Never()) }},
		"an opening with no answer": {first: func(s *stand, _ *scalesets.Row) { s.github.Break(simulator.Open, simulator.Never()) }},
		"the session of another": {first: func(s *stand, r *scalesets.Row) {
			by, _ := accountsOf(s.T, s, simulator.Token)
			c, err := by.Client(s.Context(), "token", r.Target.URL)
			s.must(err)
			held, err := c.OpenSession(s.Context(), r.GitHubID, "another")
			s.must(err)
			go func() {
				for s.Context().Err() == nil {
					if _, err := held.Poll(s.Context(), 0); err != nil {
						return
					}
				}
			}()
		}},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				r := s.serving("linux")
				b := s.begin(sized("linux", 1))
				if tc.first != nil {
					tc.first(s, &r)
				}
				b.Serve(r)
				s.pass(2 * time.Minute)
				if tc.then != nil {
					tc.then(s, b, &r)
				}
				s.pass(5 * time.Minute)
				r.State, r.Credential = scalesets.Retiring, ""
				for i := 0; !b.Close(r); i++ {
					if i == 2 {
						s.Fatal("it is not over")
					}
					s.pass(time.Minute)
				}
				if took := b.leave(); took != 0 {
					s.Errorf("with nothing left the stop took %s", took)
				}
			})
		})
	}
}

// TestASetWithARunnerIsNotOver, though the controller that finds it has not its profile, and nobody
// knows for some time by which credential to ask about it. That is no trouble of the runner.
func TestASetWithARunnerIsNotOver(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		first, r := s.begin(sized("linux", 1)), s.serving("linux")
		first.Serve(r)
		s.pass(time.Second)
		run := s.runs(time.Hour, "linux")
		s.pass(time.Minute)
		first.kill()
		b := s.begin(sized("java", 1))
		r.State, r.Credential = scalesets.Retiring, ""
		for range 90 {
			if b.Close(r) {
				s.Fatalf("it is over, and its job is %+v", s.github.Job(run))
			}
			s.pass(time.Minute)
		}
		if !s.succeeded(run) || strings.Contains(s.logged(), "a runner has trouble") {
			s.Errorf("its job is %+v, and the log says %s", s.github.Job(run), s.logged())
		}
		r.Credential = "token"
		s.until("the set is over, once somebody can ask about it", func() bool { return b.Close(r) })
		b.leave()
		s.quiet()
	})
}

// deletes takes a set away at GitHub.
func (s *stand) deletes(b *begun, r scalesets.Row) {
	s.Helper()
	at, err := Targets{b.Accounts}.At(s.Context(), "token", r.Target.URL)
	s.must(err)
	s.must(at.DeleteSet(s.Context(), r.GitHubID))
}

// TestAStopInEachStep of an opening and of a poll closes the session, and the next controller has the
// jobs that this one left: each request takes a while here, and the stop comes in each of them.
func TestAStopInEachStep(t *testing.T) {
	t.Parallel()
	for after := 500 * time.Millisecond; after < 14*time.Second; after += time.Second {
		t.Run(after.String(), func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.far = time.Second
				r := s.serving("linux")
				b := s.begin(sized("linux", 1))
				run := s.runs(time.Minute, "linux")
				b.Serve(r)
				s.pass(after)
				if took := b.leave(); took > leaves || len(s.sessions()) != 0 {
					s.Errorf("the stop took %s, and left the sessions %v", took, s.sessions())
				}
				s.far = 0 // Two that ask for one token at a time would have the clock of the bubble stand.
				next := s.begin(sized("linux", 1))
				next.Serve(r)
				s.pass(5 * time.Minute)
				if !s.succeeded(run) {
					s.Errorf("its job is %+v", s.github.Job(run))
				}
				next.leave()
				s.quiet()
			})
		})
	}
}

// TestAKillInEachStep: the next controller waits until GitHub lets the session of the dead one go.
func TestAKillInEachStep(t *testing.T) {
	t.Parallel()
	for after := 500 * time.Millisecond; after < 40*time.Second; after += 1700 * time.Millisecond {
		t.Run(after.String(), func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.far = time.Second
				r := s.serving("linux")
				b := s.begin(sized("linux", 1))
				run := s.runs(time.Minute, "linux")
				b.Serve(r)
				s.pass(after)
				b.kill()
				s.far = 0
				next := s.begin(sized("linux", 1))
				next.Serve(r)
				s.pass(12 * time.Minute)
				if !s.succeeded(run) || !next.Serve(r) {
					s.Errorf("its job is %+v, and it is open: %t", s.github.Job(run), next.Serve(r))
				}
				next.leave()
				s.quiet()
			})
		})
	}
}

// TestASetThatTheLastControllerEmptiedIsOverAtOnce, with no session to say so.
func TestASetThatTheLastControllerEmptiedIsOverAtOnce(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		r, b := s.serving("linux"), s.begin(sized("linux", 1))
		s.pass(time.Second)
		r.State = scalesets.Retiring
		if over := b.Close(r); !over || s.calls(simulator.Open) != 0 {
			s.Errorf("it is over: %t, after %d openings", over, s.calls(simulator.Open))
		}
		b.leave()
	})
}

// TestAStopWithLittleTimeEndsTheOthersAsTheyAre, and says which sets were not left.
func TestAStopWithLittleTimeEndsTheOthersAsTheyAre(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		b, r, never := s.begin(sized("linux", 1), sized("java", 2)), s.serving("linux"), s.serving("java")
		b.Serve(r)
		s.pass(time.Minute)
		s.github.Break(simulator.Everything, simulator.Never())
		ctx, end := context.WithTimeout(s.Context(), time.Second)
		defer end()
		began := time.Now()
		b.Leave(ctx)
		if took := time.Since(began); took != time.Second || !strings.Contains(s.logged(), errUnleft.Error()) {
			s.Errorf("the stop took %s, and the log is %s", took, s.logged())
		}
		told := s.logged()
		if b.Serve(r) || b.Serve(never) || b.Close(r) || b.Close(never) || s.logged() != told {
			s.Errorf("after the stop a set is served or over, or the log says more: %s", strings.TrimPrefix(s.logged(), told))
		}
		b.kill()
	})
}

// TestTheNextControllerHasTheJobsOfTheLast: GitHub says none as the next session opens, though a job
// of the set waits for its runner.
func TestTheNextControllerHasTheJobsOfTheLast(t *testing.T) {
	t.Parallel()
	play(t, func(b *simulator.Behavior) { b.OpensAtZero = true }, func(s *stand) {
		b, r := s.begin(sized("linux", 1)), s.serving("linux")
		b.Serve(r)
		s.pass(time.Second)
		s.broken = true
		run := s.runs(time.Minute, "linux")
		s.pass(10 * time.Second)
		b.leave()
		s.broken = false
		next, before := s.begin(sized("linux", 1)), s.calls(simulator.JIT)
		if s.pass(10 * time.Second); s.calls(simulator.JIT) != before {
			s.Error("a set that nobody serves yet starts a runner")
		}
		next.Serve(r)
		s.pass(4 * time.Minute)
		if !s.succeeded(run) {
			s.Errorf("its job is %+v", s.github.Job(run))
		}
		next.leave()
		s.quiet()
	})
}

// TestTheNextControllerWaitsAsTheLast after starts that failed.
func TestTheNextControllerWaitsAsTheLast(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		r := s.serving("linux")
		for range 2 {
			s.must(s.store.Update(s.Context(), func(tx *state.Tx) error { _, err := tx.RecordStartFailure(r.ID, time.Minute); return err }))
		}
		run := s.runs(time.Minute, "linux")
		b := s.begin(sized("linux", 1))
		b.Serve(r)
		s.pass(59 * time.Second)
		if n := len(s.rows()); n != 0 {
			s.Errorf("%d runners were started before the pause was over", n)
		}
		s.pass(5 * time.Minute)
		if !s.succeeded(run) {
			s.Errorf("after it the job is %+v", s.github.Job(run))
		}
		b.leave()
		s.quiet()
	})
}

// TestASetThatNeverServedOpensNoSession: nobody ever announced room for one that failed, nor for one
// that GitHub gave no id, and with no credential nobody can ask. None of it is a trouble.
func TestASetThatNeverServedOpensNoSession(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(r *scalesets.Row){
		"it failed":     func(r *scalesets.Row) { r.State = scalesets.Failed },
		"no id":         func(r *scalesets.Row) { r.State, r.GitHubID = scalesets.Creating, 0 },
		"no credential": func(r *scalesets.Row) { r.State, r.Credential = scalesets.Retiring, "" },
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				r := s.serving("linux")
				b, before := s.begin(sized("linux", 1)), len(s.github.Calls())
				change(&r)
				b.Close(r) // The pool has not looked yet, so it is not over.
				s.pass(time.Minute)
				if n := len(s.github.Calls()) - before; !b.Close(r) || n != 0 || s.logged() != "" {
					s.Errorf("it is over: %t, after GitHub was asked %d times, and the log says %s", b.Close(r), n, s.logged())
				}
				b.leave()
			})
		})
	}
}

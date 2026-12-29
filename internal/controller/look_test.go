// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// TestTheLookLeavesWhatIsBeingMade: a start takes longer than the time between two looks, and
// so does whoever wrote its row until he goes on.
func TestTheLookLeavesWhatIsBeingMade(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		c := s.control(of, new(runners.Hold), day)
		c.keep()
		c.late, s.slow = 90*time.Second, 170*time.Second
		c.start(runners.Job)
		s.pass(3 * time.Minute)
		run := s.queue(of, 10*time.Minute)
		s.pass(time.Hour)
		if got := s.github.Job(run); got.Result != simulator.Succeeded || len(s.states) != 1 {
			s.Errorf("%d credentials arrived, and the job is %+v", len(s.states), got)
		}
		if s.logged() != "" {
			s.Errorf("the log has %q", s.logged())
		}
		s.quiet()
		s.remains("two", "runner-1") // What is of another instance gives nothing to do.
		looks := s.engine.Calls(enginetest.Owned)
		s.pass(time.Hour)
		if n := s.engine.Calls(enginetest.Owned) - looks; n != 60 {
			s.Errorf("the machine was asked %d times in an hour", n)
		}
	})
}

// moved is a machine and a book where something happens while a look asks them.
type moved struct {
	runners.Machine
	runners.Book
	asks, reads, read func() // before the machine and the book are asked, and after the book was
}

func (m *moved) Owned(ctx context.Context) ([]string, error) {
	m.asks()
	return m.Machine.Owned(ctx)
}

func (m *moved) Runners(ctx context.Context) ([]runners.Runner, error) {
	m.reads()
	defer m.read()
	return m.Book.Runners(ctx)
}

// TestWhatHappensDuringALook: a runner that begins or ends meanwhile is led by one alone.
func TestWhatHappensDuringALook(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(m *moved, do func()){
		"as the machine is asked": func(m *moved, do func()) { m.asks = do },
		"as the book is read":     func(m *moved, do func()) { m.reads = do },
		"once the book was read":  func(m *moved, do func()) { m.read = do },
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				of := s.set("linux")
				lasts := 10 * time.Second
				if name != "once the book was read" {
					lasts, s.slow = 10*time.Minute, 30*time.Second // It is still being made when it is seen.
				}
				run := s.queue(of, lasts)
				c := s.control(of, new(runners.Hold), day)
				nothing := func() {}
				m := &moved{Machine: c.Machine, Book: c.Book, asks: nothing, reads: nothing, read: nothing}
				set(m, sync.OnceFunc(func() {
					if s.last == 0 {
						c.start(runners.Job)
					}
					time.Sleep(20 * time.Second) //nolint:forbidigo // in a bubble it moves the simulated clock, and waits for no machine
				}))
				c.Machine, c.Book = m, m
				if name == "once the book was read" {
					c.start(runners.Job) // And it ends meanwhile.
				}
				c.keep()
				s.pass(time.Hour)
				if got := s.github.Job(run); got.Result != simulator.Succeeded || s.logged() != "" {
					s.Errorf("the job is %+v, and the log has %q", got, s.logged())
				}
				s.quiet()
			})
		})
	}
}

// seeing is a machine whose list is not what it has: it is old, or a part with an error.
type seeing struct {
	runners.Machine
	names []string
	fails atomic.Bool
}

func (m *seeing) Owned(context.Context) ([]string, error) {
	if m.fails.Load() {
		return m.names, engine.ErrUnavailable
	}
	return m.names, nil
}

// TestDockerIsAskedBeforeAnythingIsRemoved: a list may be older than what is there. It names
// one that is no more, and has not the one that has a job.
func TestDockerIsAskedBeforeAnythingIsRemoved(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		run := s.queue(of, 10*time.Minute)
		c := s.control(of, new(runners.Hold), day)
		c.start(runners.Job)
		s.pass(time.Minute)
		c.stop()
		c = s.control(of, new(runners.Hold), day)
		c.Machine = &seeing{Machine: c.Machine, names: []string{"runner-0"}}
		c.keep()
		s.pass(time.Hour)
		if got := s.github.Job(run); got.Result != simulator.Succeeded || s.logged() != "" {
			s.Errorf("the job is %+v, and the log has %q", got, s.logged())
		}
		s.quiet()
	})
}

// TestAListThatFailsGivesNoStep, of the machine or of the store, also when it says a part. It is
// told once and read again soon.
func TestAListThatFailsGivesNoStep(t *testing.T) {
	t.Parallel()
	for name, fail := range map[string]func(s *stand, c *controlled) (mend func()){
		"the machine fails": func(s *stand, _ *controlled) func() {
			return s.engine.Break(enginetest.Owned, enginetest.Always(engine.ErrUnavailable))
		},
		"the machine never answers": func(s *stand, _ *controlled) func() { return s.engine.Break(enginetest.Owned, enginetest.Never()) },
		"the machine says a part": func(_ *stand, c *controlled) func() {
			part := &seeing{Machine: c.Machine, names: []string{"runner-2"}}
			part.fails.Store(true)
			c.Machine = part
			return func() { part.fails.Store(false) }
		},
		"the store fails": func(s *stand, _ *controlled) func() { return s.store.Break(statetest.Reads, statetest.Always(errDisk)) },
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				of := s.set("linux")
				c := s.control(of, new(runners.Hold), day)
				id := c.start(runners.Job)
				s.pass(time.Minute)
				c.stop()
				s.must(s.store.Update(s.Context(), func(tx *state.Tx) error { return tx.MarkRunnerFinished(id, state.End{}) }))
				things := s.has("one", "runner-1") + s.remains("one", "runner-2")
				c = s.control(of, new(runners.Hold), day)
				mend, asked := fail(s, c), len(s.github.Calls())
				c.keep()
				s.pass(10 * time.Minute)
				if n := s.has("one", "runner-1") + s.has("one", "runner-2"); n != things || len(s.github.Calls()) != asked {
					s.Errorf("of %d things %d are there, and GitHub was asked %v", things, n, s.github.Calls()[asked:])
				}
				if n := strings.Count(s.logged(), "the look for"); n != 1 {
					s.Errorf("it is told %d times: %s", n, s.logged())
				}
				mend()
				s.pass(36 * time.Second) // A call that was on its way has half a minute, and then five seconds go by.
				s.quiet(simulator.RunnerIdle)
			})
		})
	}
}

// TestAStopOfTheLook is no trouble, and waits for whom the look found.
func TestAStopOfTheLook(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.removed("runner-1", of)
		mend := s.engine.Break(enginetest.Owned, enginetest.Never())
		s.far = 10 * time.Second // This way to GitHub does not hear that a call is over, and is left alone after a second.
		for _, waits := range []time.Duration{0, time.Second} {
			c := s.control(of, new(runners.Hold), day)
			c.keep()
			s.pass(time.Second)
			began := time.Now()
			if c.stop(); time.Since(began) != waits || s.logged() != "" {
				s.Errorf("it stopped after %s, not %s, and the log has %q", time.Since(began), waits, s.logged())
			}
			s.pass(s.far)
			mend()
		}
	})
}

// TestALookThatFailsAgainIsToldAgain, when it had gone well since.
func TestALookThatFailsAgainIsToldAgain(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.control(s.set("linux"), new(runners.Hold), day).keep()
		for range 2 {
			s.pass(2 * time.Minute)
			s.engine.Break(enginetest.Owned, enginetest.Times(3, engine.ErrUnavailable))
		}
		s.pass(2 * time.Minute)
		if n := strings.Count(s.logged(), "the look for"); n != 2 {
			s.Errorf("it is told %d times: %s", n, s.logged())
		}
	})
}

// TestAnEngineThatIsGoneGivesNoAnswer, and one that refuses does: the controller ends when it
// has none for too long.
func TestAnEngineThatIsGoneGivesNoAnswer(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		machine := s.control(s.set("linux"), new(runners.Hold), day).Machine
		for why, gone := range map[error]bool{engine.ErrUnavailable: true, errDisk: false} {
			mend := s.engine.Break(enginetest.Owned, enginetest.Always(why))
			if _, err := machine.Owned(s.Context()); !errors.Is(err, why) || errors.Is(err, runners.ErrNoAnswer) != gone {
				s.Errorf("it gives %v", err)
			}
			mend()
		}
	})
}

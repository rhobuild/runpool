// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"errors"
	"fmt"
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

// What a store has taken when it takes no more: each write of a runner, in its order. The last two
// come in any order.
const (
	theRow = iota + 1
	thatItIsProvisioned
	thatItIsRegistered
	thatItHasAJob
	thatItIsFinished
	oneOfTheLast
)

// lasts is how long a job takes, and over is when its runner has ended for long enough that the
// machine waits for no store, also for one that gives no answer.
const lasts, over = 10 * time.Minute, 16 * time.Minute

// jobOn starts a runner for a job with a store that takes so many writes, and then goes wrong. Its
// controller looks each minute for whom nobody leads.
func (s *stand) jobOn(taken int, fault statetest.Fault) (c *controlled, id int64, mend func()) {
	s.Helper()
	of := s.set("linux")
	s.queue(of, lasts)
	c = s.control(of, new(runners.Hold), day)
	c.keep()
	mend = s.store.Break(statetest.Writes, fault.After(taken))
	return c, c.start(runners.Job), mend
}

// ran judges the row of a runner that had its job, and how long that was.
func (s *stand) ran(id int64) {
	s.Helper()
	r := s.rows()[id]
	if r.ExitCode == nil || *r.ExitCode != 0 || r.StopReason != "" || r.State != state.RunnerRemoved {
		s.Errorf("the store has %+v", r)
	}
	if worked := r.FinishedAt.Sub(r.FirstBusyAt); r.FirstBusyAt.IsZero() || worked < lasts-time.Second || worked > lasts+time.Second {
		s.Errorf("it had a job from %s to %s, which is %s", r.FirstBusyAt, r.FinishedAt, worked)
	}
}

// TestAFullStoreKeepsNothingOfAJob on the machine or at GitHub, from whichever write on it takes
// none. Nobody leads the runner twice meanwhile, and once the store is mended its row says when
// it had its job and when it finished.
func TestAFullStoreKeepsNothingOfAJob(t *testing.T) {
	t.Parallel()
	for how, fault := range map[string]statetest.Fault{"it refuses": statetest.Always(errDisk), "it never answers": statetest.Never()} {
		for taken := theRow; taken <= oneOfTheLast; taken++ {
			t.Run(fmt.Sprintf("%s/after %d", how, taken), func(t *testing.T) {
				play(t, nil, func(s *stand) {
					_, id, mend := s.jobOn(taken, fault)
					s.pass(over)
					if n := s.has("one", "runner-1"); n != 0 {
						s.Errorf("%d things are left on the machine", n)
					}
					if n := s.calls(simulator.RemoveRunner); (n == 1) != (taken >= thatItIsProvisioned) {
						s.Errorf("GitHub was asked %d times to remove it", n)
					}
					s.pass(time.Hour)
					if _, there := s.rows()[id]; !there {
						s.Error("the store took nothing, and has no more to wait for")
					}
					asked := s.calls(simulator.RemoveRunner)
					mend()
					s.pass(10 * time.Second)
					told := 1
					if taken >= thatItIsRegistered {
						s.ran(id)
					} else {
						told++ // That it gets no credential for it is told too.
					}
					if n := strings.Count(s.logged(), "a runner has trouble"); n != told {
						s.Errorf("a store that takes nothing is told %d times and not %d: %s", n, told, s.logged())
					}
					if n := s.calls(simulator.RemoveRunner); n != asked {
						s.Errorf("GitHub was asked %d times more to remove it", n-asked)
					}
					s.quiet(simulator.JobUnserved)
				})
			})
		}
	}
}

// TestThePlaceIsFreeOnceTheStoreSaysIt, and not when the machine has nothing more: with the one
// place taken by two, neither count of them would be right.
func TestThePlaceIsFreeOnceTheStoreSaysIt(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		c, _, mend := s.jobOn(thatItHasAJob, statetest.Always(errDisk))
		s.pass(over)
		if n := s.has("one", "runner-1"); n != 0 {
			s.Errorf("%d things are left on the machine", n)
		}
		mend()
		if _, err := s.write("runner-2", runners.Job, c.of); !errors.Is(err, state.ErrNoRoom) {
			s.Errorf("before the store has its end it says %v", err)
		}
		s.pass(10 * time.Second)
		if _, err := s.write("runner-2", runners.Job, c.of); err != nil {
			s.Errorf("once the store has all of it it says %v", err)
		}
	})
}

// TestWhatEndedIsWrittenInItsOrder by a store that comes back between any two writes, each time
// after the job is over: it refuses a step that comes before its time, and would refuse it for ever.
func TestWhatEndedIsWrittenInItsOrder(t *testing.T) {
	t.Parallel()
	for taken := thatItIsRegistered; taken <= oneOfTheLast; taken++ {
		t.Run(fmt.Sprint("after ", taken), func(t *testing.T) {
			play(t, nil, func(s *stand) {
				_, id, _ := s.jobOn(taken, statetest.Times(200, errDisk))
				s.pass(time.Hour)
				s.ran(id)
				if strings.Contains(s.logged(), runners.ErrOver.Error()) {
					s.Errorf("the log has %q", s.logged())
				}
				s.quiet()
			})
		})
	}
}

// TestAKillBeforeTheWritingEndsTheRunner: the next controller finds a row and nothing of its
// runner, and closes it. How the runner ended is lost, and no more. A kill waits for no store.
func TestAKillBeforeTheWritingEndsTheRunner(t *testing.T) {
	t.Parallel()
	for how, fault := range map[string]statetest.Fault{"it refuses": statetest.Always(errDisk), "it never answers": statetest.Never()} {
		for taken := theRow; taken <= oneOfTheLast; taken++ {
			t.Run(fmt.Sprintf("%s/after %d", how, taken), func(t *testing.T) {
				play(t, nil, func(s *stand) {
					c, id, mend := s.jobOn(taken, fault)
					s.pass(over)
					began := time.Now()
					if c.stop(); time.Since(began) != 0 {
						s.Errorf("it stopped after %s", time.Since(began))
					}
					c.next(mend)
					s.pass(time.Minute)
					if r := s.rows()[id]; (taken == thatItIsRegistered || taken == thatItHasAJob) && (r.State != state.RunnerRemoved || r.ExitCode != nil || r.StopReason != "") {
						s.Errorf("the store has %+v", r)
					}
					s.quiet(simulator.JobUnserved)
				})
			})
		}
	}
}

// TestAStopInOrderWritesWhatTheStoreTakesAgain, though nobody had asked it since it was mended. It
// waits for a few seconds at the most, also for a store that gives no answer.
func TestAStopInOrderWritesWhatTheStoreTakesAgain(t *testing.T) {
	t.Parallel()
	for how, tc := range map[string]struct {
		fault statetest.Fault
		mends bool
		waits time.Duration
	}{
		"it is mended":     {statetest.Always(errDisk), true, 0},
		"it refuses":       {statetest.Always(errDisk), false, 0},
		"it never answers": {statetest.Never(), false, 5 * time.Second},
	} {
		t.Run(how, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				c, id, mend := s.jobOn(thatItHasAJob, tc.fault)
				s.pass(over)
				if tc.mends {
					mend()
				}
				if took := c.leave(); took > tc.waits {
					s.Errorf("it stopped after %s", took)
				}
				if tc.mends {
					s.ran(id)
				} else if !strings.Contains(s.logged(), "that it is finished, that GitHub has no such runner, that it is removed") {
					s.Errorf("nothing says what the store does not have: %s", s.logged())
				}
				c.next(mend)
				s.pass(time.Minute)
				s.quiet(simulator.JobUnserved)
			})
		})
	}
}

// TestAnEndThatOnlyTheLogHas is in it before the containers go, since a kill may come at any time.
func TestAnEndThatOnlyTheLogHas(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.queue(of, lasts)
		c := s.control(of, new(runners.Hold), 5*time.Minute) // It is stopped by its limit.
		s.store.Break(statetest.Writes, statetest.Always(errDisk).After(thatItHasAJob))
		c.start(runners.Job)
		for s.pass(5 * time.Minute); s.has("one", "runner-1") != 0; s.pass(time.Second) {
		}
		c.stop()
		if said := fmt.Sprintf("end.exit_code=%d end.stop_reason=%s", stopped, runners.JobTimeout); !strings.Contains(s.logged(), said) {
			s.Errorf("the log has no %q: %s", said, s.logged())
		}
	})
}

// TestWhatAnEngineMakesLateIsRemoved also while the store does not have that its runner is gone.
func TestWhatAnEngineMakesLateIsRemoved(t *testing.T) {
	t.Parallel()
	for _, taken := range []int{theRow, thatItIsProvisioned, thatItHasAJob} {
		t.Run(fmt.Sprint("after ", taken), func(t *testing.T) {
			play(t, nil, func(s *stand) {
				s.jobOn(taken, statetest.Always(errDisk))
				s.pass(over)
				s.remains("one", "runner-1")
				s.pass(2 * time.Minute)
				if n := s.has("one", "runner-1"); n != 0 {
					s.Errorf("%d things are left on the machine", n)
				}
			})
		})
	}
}

// TestAKillLosesNoEndThatTheStoreIsSlowToTake: what is left of the runner stays for a while, and
// says to the next controller how it ended.
func TestAKillLosesNoEndThatTheStoreIsSlowToTake(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		c, id, mend := s.jobOn(thatItHasAJob, statetest.Never())
		for s.end(id) == (runners.End{}) {
			s.pass(time.Second)
		}
		s.pass(5 * time.Minute)
		began := time.Now()
		if c.stop(); time.Since(began) != 0 {
			s.Errorf("it stopped after %s", time.Since(began))
		}
		c.next(mend)
		s.pass(time.Minute)
		if r := s.rows()[id]; r.ExitCode == nil || *r.ExitCode != 0 {
			s.Errorf("the store has %+v", r)
		}
		s.quiet()
	})
}

// TestARemovedRunnerIsTakenOutOfGitHubOnce, though for an hour the store does not take that it is
// no more there: a look of each minute finds its row, and whoever took it out still leads it.
func TestARemovedRunnerIsTakenOutOfGitHubOnce(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.removed("runner-1", of)
		c := s.control(of, new(runners.Hold), day)
		mend := s.store.Break(statetest.Writes, statetest.Always(errDisk)) // before the first look, which writes too
		c.keep()
		s.pass(time.Hour)
		if n := s.calls(simulator.FindRunner); n != 1 || len(s.rows()) != 1 {
			s.Errorf("GitHub was asked %d times for it, and the store has %+v", n, s.rows())
		}
		mend()
		s.pass(10 * time.Second)
		if rows := s.rows(); len(rows) != 0 {
			s.Errorf("the store has %+v", rows)
		}
	})
}

// TestAFailedStartIsCountedLate when the store refused it, so the next controller waits too.
func TestAFailedStartIsCountedLate(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.engine.Break(enginetest.Start, enginetest.Times(1, engine.ErrUnavailable))
		c, _, mend := s.jobOn(theRow, statetest.Always(errDisk))
		s.pass(time.Hour)
		if n := s.has("one", "runner-1"); n != 0 {
			s.Errorf("%d things are left on the machine", n)
		}
		mend()
		s.pass(10 * time.Second)
		c.stop()
		if _, at := s.control(c.of, new(runners.Hold), day).Next(); time.Until(at) <= 0 {
			s.Error("the next controller does not wait")
		}
		s.quiet(simulator.JobUnserved)
	})
}

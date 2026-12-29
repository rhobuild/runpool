// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// remains makes all that a runner has on the machine, for no controller, and gives how many
// things that is.
func (s *stand) remains(instance, runner string) (things int) {
	s.Helper()
	job := s.job
	job.Instance, job.Runner = instance, runner
	uplink, err := s.engine.Uplink(s.Context(), instance)
	s.must(err)
	job.Uplink = uplink
	nobody := errors.New("nobody gives it a credential")
	refuse := func(context.Context, string) (secret.Text, error) { return secret.Text{}, nobody }
	if _, err := s.maker.Run(s.Context(), job, refuse, capsule.Tell{Busy: func() {}, Trouble: func(error) {}}); !errors.Is(err, nobody) {
		s.Fatal(err)
	}
	return s.has(instance, runner)
}

// has is how many things of a runner the machine has.
func (s *stand) has(instance, runner string) (things int) {
	for _, one := range s.engine.Left() {
		if one.Owner.Instance == instance && one.Owner.Runner == runner {
			things++
		}
	}
	return things
}

// removed gives a runner the row of one that only GitHub may still have.
func (s *stand) removed(name string, of set) runners.Runner {
	s.Helper()
	r, err := s.write(name, runners.Job, of)
	s.must(err)
	s.must(s.store.Update(s.Context(), func(tx *state.Tx) error {
		return errors.Join(tx.MarkRunnerProvisioned(r.ID), tx.MarkRunnerFinished(r.ID, state.End{}), tx.MarkRunnerRemoved(r.ID))
	}))
	return r
}

// next ends a controller, mends what was broken and begins another one, which looks for what
// the first left.
func (c *controlled) next(mend func()) *controlled {
	c.stop()
	mend()
	c.s.store = c.s.store.Restart()
	c.s.pass(2 * time.Second)
	next := c.s.control(c.of, new(runners.Hold), time.Hour)
	next.keep()
	return next
}

// TestARestartBetweenAnyTwoSteps ends no job and leaves nothing of the runner: a controller
// ends in each call that a life makes to the store and to the engine, before it is done.
func TestARestartBetweenAnyTwoSteps(t *testing.T) {
	t.Parallel()
	for name, system := range map[string]struct {
		first  int // the calls before those of the life
		breaks func(s *stand, after int) (mend func())
		calls  func(s *stand) int
	}{
		"store": {1, func(s *stand, n int) func() { return s.store.Break(statetest.Writes, statetest.Never().After(n)) },
			func(s *stand) int { return s.store.Calls(statetest.Writes) }},
		"engine": {0, func(s *stand, n int) func() {
			return s.engine.Break(enginetest.Everything, enginetest.Never().After(n))
		},
			func(s *stand) int { return s.engine.Calls(enginetest.Everything) }},
	} {
		for n, over := 0, false; !over && n < 50; n++ {
			t.Run(fmt.Sprintf("%s/%d", name, n), func(t *testing.T) {
				play(t, nil, func(s *stand) {
					of := s.set("linux")
					run := s.queue(of, 2*time.Minute)
					c := s.control(of, new(runners.Hold), time.Hour)
					before := system.calls(s) + system.first + n
					mend := system.breaks(s, system.first+n)
					c.start(runners.Job)
					over = true
					for began := time.Now(); over && time.Since(began) < 10*time.Minute; over = system.calls(s) <= before {
						s.pass(time.Second)
					}
					if over && n == 0 {
						s.Error("no call was broken")
					}
					c.next(mend)
					s.pass(2 * time.Hour)
					if got := s.github.Job(run); len(s.states) > 0 && got.Result != simulator.Succeeded {
						s.Errorf("the job is %+v", got)
					}
					s.quiet(simulator.JobUnserved, simulator.RunnerIdle)
				})
			})
		}
	}
}

// TestWhatHappensWithNoController is found by the next one: a job that ended has its code, and
// a container that was taken away leaves a runner of which nobody knows how it ended. Each finished
// when that was seen, since the count holds it against what GitHub says from then on.
func TestWhatHappensWithNoController(t *testing.T) {
	t.Parallel()
	for name, code := range map[string]*int{"the job ends": new(0), "its container is taken away": nil} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				of := s.set("linux")
				s.queue(of, 10*time.Minute)
				c := s.control(of, new(runners.Hold), day)
				id := c.start(runners.Job)
				s.pass(time.Minute)
				c.stop()
				if code == nil {
					s.must(s.maker.Remove(s.Context(), "one", s.rows()[id].Name))
				}
				s.pass(20 * time.Minute)
				c.next(func() {})
				s.pass(time.Second)
				r := s.rows()[id]
				if (r.ExitCode == nil) != (code == nil) || code != nil && *r.ExitCode != *code || r.StopReason != "" || r.State != state.RunnerRemoved || time.Since(r.FinishedAt) > time.Second {
					s.Errorf("the store has %+v", r)
				}
				s.pass(time.Hour)
				s.quiet()
			})
		})
	}
}

// TestARowThatWasWrittenWithAnError has nobody who starts its runner, and is closed.
func TestARowThatWasWrittenWithAnError(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		c := s.control(s.set("linux"), new(runners.Hold), day)
		c.keep()
		if _, err := c.Crew.Add("runner-1", func() (runners.Runner, error) {
			r, err := s.write("runner-1", runners.Job, c.of)
			s.must(err)
			return r, errDisk
		}); !errors.Is(err, errDisk) {
			s.Error(err)
		}
		s.pass(time.Minute + time.Second)
		if rows := s.rows(); len(rows) != 0 {
			s.Errorf("the store has %+v", rows)
		}
	})
}

// TestWhatNoRowKnowsIsRemoved: what an engine made after a start that failed, or after nothing
// was found of a runner. What is of the instance itself, or of another one, stays.
func TestWhatNoRowKnowsIsRemoved(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		c := s.control(s.set("linux"), new(runners.Hold), day)
		c.keep()
		s.engine.Break(enginetest.OpenJobNetwork, enginetest.Times(1, engine.ErrUnavailable))
		c.start(runners.Job)
		s.pass(time.Second)
		s.must(s.engine.MakeVolume(s.Context(), "cache", engine.Owner{Instance: "one", Part: engine.PartCache}))
		s.remains("one", "runner-1")
		s.remains("one", "runner-7")
		s.engine.Place(engine.KindNetwork, "late", engine.Owner{Instance: "one", Part: engine.PartNetwork, Runner: "runner-8"}.Labels()) // and nothing else
		// This one no engine removes, since nothing says what it is for. It keeps no other.
		s.engine.Place(engine.KindNetwork, "odd", engine.Owner{Instance: "one", Runner: "runner-0"}.Labels())
		others := s.remains("two", "runner-1")
		s.engine.Break(enginetest.Remove, enginetest.Never())
		s.pass(90 * time.Second)
		s.engine.Break(enginetest.Remove, enginetest.Times(2, engine.ErrUnavailable))
		s.pass(time.Minute)
		if a, b, c := s.has("one", "runner-1"), s.has("one", "runner-7"), s.has("one", "runner-8"); a != 0 || b != 0 || c != 0 {
			s.Errorf("%d, %d and %d things are left", a, b, c)
		}
		if n := s.has("two", "runner-1"); n != others || others == 0 {
			s.Errorf("another instance had %d things, and has %d", others, n)
		}
		if own, other := s.has("one", ""), s.has("two", ""); own != 2 || other != 1 {
			s.Errorf("the instances have %d and %d things of their own; want an uplink and a volume, and an uplink", own, other)
		}
	})
}

// TestWhatComesOfAnAbsentRunnerIsRemoved: a runner that only GitHub still had is over once it is
// absent there, and whoever took it out leads it no more.
func TestWhatComesOfAnAbsentRunnerIsRemoved(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		r := s.removed("runner-1", of)
		s.control(of, new(runners.Hold), day).keep()
		s.pass(time.Second)
		if rows := s.rows(); len(rows) != 0 {
			s.Fatalf("the store has %+v", rows)
		}
		s.remains("one", r.Name)
		s.pass(time.Minute)
		if n := s.has("one", r.Name); n != 0 {
			s.Errorf("%d things are left", n)
		}
	})
}

// TestGitHubAndTheMachineWaitForNoOther: a removed runner is taken out of GitHub while the machine
// removes nothing, and what comes late of one that GitHub keeps is removed all the same.
func TestGitHubAndTheMachineWaitForNoOther(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.queue(of, 10*time.Minute)
		c := s.control(of, new(runners.Hold), day)
		id := c.start(runners.Job)
		s.pass(5 * time.Minute)
		mend := s.github.Break(simulator.Everything, simulator.Always(http.StatusServiceUnavailable))
		s.pass(6 * time.Minute)
		if r := s.rows()[id]; r.State != state.RunnerRemoved || !r.AbsentAtGitHubSince.IsZero() {
			s.Fatalf("the store has %+v", r)
		}
		c = c.next(func() {})
		s.pass(time.Second)
		s.remains("one", "runner-1")
		s.pass(time.Minute)
		if n := s.has("one", "runner-1"); n != 0 {
			s.Errorf("%d things wait for GitHub", n)
		}
		s.remains("one", "runner-1")
		s.engine.Break(enginetest.Remove, enginetest.Never()) // before the first look, which removes too
		c.next(mend)
		s.pass(time.Second)
		if r, there := s.rows()[id]; there && r.AbsentAtGitHubSince.IsZero() {
			s.Error("GitHub was not asked while the machine removes nothing")
		}
	})
}

// TestEachRunnerIsLedByItsSet, and one whose set has nobody is told and goes on.
func TestEachRunnerIsLedByItsSet(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		s.room = 3
		sets := []set{s.set("linux"), s.set("other"), s.set("third")}
		var before, after []*controlled
		var ids []int64
		for _, of := range sets {
			before = append(before, s.control(of, new(runners.Hold), day))
			ids = append(ids, before[len(before)-1].start(runners.Job))
			s.pass(time.Second)
		}
		for i, c := range before {
			c.stop()
			after = append(after, s.control(sets[i], new(runners.Hold), day))
		}
		after[0].keep(after[1])
		s.pass(2 * time.Minute)
		for i, c := range after {
			c.ScaleDown(ids[i])
		}
		s.pass(time.Minute)
		if a, b := s.end(ids[0]).StopReason, s.end(ids[1]).StopReason; a != runners.ScaledDown || b != runners.ScaledDown {
			s.Errorf("they finished as %q and %q", a, b)
		}
		if r := s.rows()[ids[2]]; r.State != state.RunnerRegistered || strings.Count(s.logged(), r.Name) != 1 {
			s.Errorf("the third is %s, and the log has %q", r.State, s.logged())
		}
	})
}

// TestARowIsReadWhole: the count and whoever leads a runner know of it what its row says. Each
// moment is another one, so that none is read for another.
func TestARowIsReadWhole(t *testing.T) {
	t.Parallel()
	at := func(second int64) time.Time { return time.Unix(second, 0) }
	got := runnerOf(state.Runner{ID: 1, Name: "runner-1", Purpose: state.ForJob, ScaleSetID: 2, Profile: "linux",
		ImageReference: "java", ImageDigest: "sha256:1", RunnerVersion: "2.339.1",
		Size: state.Resources{NanoCPUs: 4, MemoryBytes: 5, SwapBytes: 6}, State: state.RunnerRemoved, GitHubID: 3,
		CreatedAt: at(1), ProvisionedAt: at(2), RegisteredAt: at(3), FirstBusyAt: at(4), FinishedAt: at(5), RemovedAt: at(6),
		StopDueAt: at(7), AbsentFromAssignedJobsSince: at(8), AbsentAtGitHubSince: at(9)})
	want := runners.Runner{ID: 1, Name: "runner-1", Purpose: runners.Job, ScaleSetID: 2, Profile: "linux",
		Image: runners.Image{Reference: "java", Digest: "sha256:1", RunnerVersion: "2.339.1"},
		Size:  runners.Resources{NanoCPUs: 4, MemoryBytes: 5, SwapBytes: 6}, State: runners.Removed, GitHubID: 3,
		RegisteredAt: at(3), FirstBusyAt: at(4), FinishedAt: at(5),
		StopDueAt: at(7), AbsentFromAssignedJobsSince: at(8), AbsentAtGitHubSince: at(9)}
	if got != want {
		t.Errorf("the row is read as %+v; want %+v", got, want)
	}
	r := reflect.ValueOf(got) // A new field is not in what is wanted here.
	for i := range r.NumField() {
		if r.Field(i).IsZero() {
			t.Errorf("it has no %s", r.Type().Field(i).Name)
		}
	}
}

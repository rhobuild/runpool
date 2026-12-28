// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// step is a change that a controller has the store keep, or a call of it to the engine or to GitHub,
// and which one of its kind it is.
type step struct {
	kind   string
	number int
}

// killed is a controller that dies as it comes to a step. Neither that one is done nor any after it, so
// the one before it was done by a controller that may never have heard of it.
type killed struct {
	*program
	at step

	mu   sync.Mutex
	came map[string]int // the steps of each kind
	dead bool
}

func (k *killed) comes(kind string) (dead bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.dead {
		return true
	}
	k.came[kind]++
	if k.dead = k.at == (step{kind, k.came[kind]}); k.dead {
		k.kill()
	}
	return k.dead
}

// vary are the kinds of which one life may have fewer than another. Of two calls that come at one moment
// either may go first, which may save a poll or a sign of life.
var vary = []string{"GitHub " + string(simulator.Poll), "keep SaveLoop"}

// killing has GitHub give a job to a controller that dies at a step, or at none, and then another job to
// whoever goes on. It gives the steps that came until the first job was over or its controller dead.
func killing(t *testing.T, at step) (came map[string]int) {
	play(t, nil, func(s *stand) {
		f := s.asked()
		f.Targets[0].CacheVolume = true
		k := &killed{program: s.run(s.parts(f)), at: at, came: map[string]int{}}
		s.pass(time.Minute)
		gone := errors.New("whoever asks is dead")
		mends := []func(){
			s.store.Break(statetest.Commits, statetest.Always(gone).Of(func(change string) bool { return k.comes("keep " + change) })),
			s.engine.Break(enginetest.Everything, enginetest.Always(gone).Of(func(c enginetest.Call) bool { return k.comes("engine " + string(c)) })),
			s.github.Break(simulator.Everything, simulator.Never().Of(func(r simulator.Route) bool { return k.comes("GitHub " + string(r)) })),
		}
		has := func(is func(r state.Runner) bool) bool {
			return slices.ContainsFunc(slices.Collect(maps.Values(s.rows())), is)
		}
		over := func(run simulator.Run) bool {
			return !s.github.Job(run).Ended.IsZero() && !has(func(r state.Runner) bool { return r.RemovedAt.IsZero() || r.AbsentAtGitHubSince.IsZero() })
		}
		run := s.runs(time.Minute, "linux")
		defer func() {
			if s.Failed() {
				s.Logf("its job is %+v, the runners are %+v, and the log says\n%s", s.github.Job(run), s.rows(), s.logged())
			}
		}()
		s.until("its job and its runner are over, or its controller", func() bool { return len(k.ended) > 0 || over(run) })
		for _, mend := range mends {
			mend()
		}

		last, but := k.program, []simulator.Rule{}
		if k.dead {
			k.dies()
			if k.came["GitHub "+string(simulator.RemoveRunner)] > 0 { // The next one asks it too, and knows of no call before its own.
				but = append(but, simulator.CallRepeated)
			}
			if s.given.Load() == 0 && has(func(r state.Runner) bool { return r.State == state.RunnerRegistered }) {
				// Its credential was written down and not sent, which nobody can tell from one that arrived.
				// GitHub gives the job again after a wait of its own.
				but = append(but, simulator.JobUnserved)
			}
			last = s.run(s.parts(f))
			s.until("its job and its runner are over, with the next controller", func() bool { return over(run) })
		} else if at != (step{}) && (at.number == 1 || !slices.Contains(vary, at.kind)) {
			s.Errorf("it never died, and came to %v", k.came)
		}
		another := s.runs(time.Second, "linux")
		s.until("another job and its runner are over", func() bool { return over(another) })
		s.until("the store shows no runner", func() bool { return len(s.rows()) == 0 })
		last.leaves()
		s.quiet(but...)
		var caches []string
		for _, left := range s.engine.Left() {
			if left.Owner.Part == engine.PartCache {
				caches = append(caches, left.Name)
			}
		}
		if n := s.given.Load(); !s.succeeded(run) || !s.succeeded(another) || n != 2 {
			s.Errorf("two jobs took %d runners, and the second is %+v", n, s.github.Job(another))
		}
		if first, second := s.volumeOf(run), s.volumeOf(another); second != first || !slices.Equal(caches, []string{first}) {
			s.Errorf("the jobs had the cache volumes %q and %q, and the machine has %q", first, second, caches)
		}
		came = k.came
	})
	return came
}

// TestKilledAtEachStep: whenever its controller is killed a job runs once, and leaves nothing on the
// machine, in the store or at GitHub but its cache, which the next one has. The steps are those of a
// controller that nobody kills, and each life has to come to its own, but for those that vary.
func TestKilledAtEachStep(t *testing.T) {
	t.Parallel()
	came := killing(t, step{})
	for _, kind := range slices.Sorted(maps.Keys(came)) {
		for i := range came[kind] {
			t.Run(fmt.Sprintf("%s %d", kind, i+1), func(t *testing.T) {
				t.Parallel()
				killing(t, step{kind, i + 1})
			})
		}
	}
}

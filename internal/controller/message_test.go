// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/controller/listen"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// kept is all that the store has of a set.
type kept struct {
	Set     state.ScaleSet
	Runners map[string]state.Runner
}

// knows gives what the store has of a set now.
func (s *stand) knows(of set) (k kept) {
	s.Helper()
	k.Runners = map[string]state.Runner{}
	for _, r := range s.rows() {
		if r.ScaleSetID == of.id {
			k.Runners[r.Name] = r
		}
	}
	s.must(s.store.View(s.Context(), func(v *state.View) error {
		all, err := v.ScaleSets()
		for _, one := range all {
			if one.ID == of.id {
				k.Set = one
			}
		}
		return err
	}))
	return k
}

// keeps writes a message down, as the listener of a set does.
func (s *stand) keeps(of set, u githubactions.Update) error {
	return Messages{s.store.Store}.Keep(s.Context(), of.id, u)
}

// adds gives a set its runners, each with its row alone.
func (s *stand) adds(of set, names ...string) {
	s.Helper()
	s.room += int64(len(names))
	for _, name := range names {
		_, err := s.write(name, runners.Job, of)
		s.must(err)
	}
}

// startOf and endOf are the job of a runner, as a message tells that it started and that it ended.
func startOf(runner string) githubactions.Job {
	return githubactions.Job{Owner: "acme", Repository: "app", Name: "test", Run: 12, Labels: []string{"linux"}, Runner: runner}
}

func endOf(runner string) githubactions.Job {
	j := startOf(runner)
	j.Result, j.Finished = simulator.Failed, time.Now()
	return j
}

// jobEnded is what the store keeps of endOf.
var jobEnded = state.Job{Repository: repository, Name: "test", RunID: 12, Labels: []string{"linux"}, Result: simulator.Failed}

// TestAMessageIsKeptWhole or not at all, whichever of its writes fails. With half of it the
// number of jobs would be of another moment than the runners that have them.
func TestAMessageIsKeptWhole(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.adds(of, "one", "two")
		u := githubactions.Update{ID: 1, Assigned: 1, Counted: true, Started: []githubactions.Job{startOf("one")}, Completed: []githubactions.Job{endOf("two")}}
		s.pass(time.Minute)
		before, broken := s.knows(of), errors.New("the disk fails")
		fails := func(call statetest.Call, after int) bool {
			mend := s.store.Break(call, statetest.Times(1, broken).After(after))
			defer mend()
			err := s.keeps(of, u)
			if err == nil {
				return false
			}
			if now := s.knows(of); !errors.Is(err, broken) || strings.Count(err.Error(), broken.Error()) != 1 || !reflect.DeepEqual(now, before) {
				s.Errorf("with the %s after %d broken it says %v, and the store has %+v; want that error once, and %+v", call, after, err, now, before)
			}
			return true
		}
		if !fails(statetest.Commits, 0) {
			s.Error("a commit that fails is told by nobody")
		}
		writes := 0
		for fails(statetest.Statements, writes) {
			writes++
		}
		if writes < 4 { // the number, the labels and two jobs
			s.Errorf("%d statements could fail; want each of them", writes)
		}
		now := s.knows(of)
		one, two, moment := now.Runners["one"], now.Runners["two"], time.Now().UTC().Truncate(time.Millisecond)
		started := jobEnded
		started.Result = ""
		if now.Set.AssignedJobs != 1 || !now.Set.AssignedJobsCountedAt.Equal(moment) || !now.Set.Labels[0].LastRequestedAt.Equal(moment) {
			s.Errorf("the store has the set as %+v; want one job and its label asked for at %s", now.Set, moment)
		}
		if !reflect.DeepEqual(one.Job, started) || !one.AbsentFromAssignedJobsSince.IsZero() {
			s.Errorf("the job that started is %+v, and its runner is counted no more since %s", one.Job, one.AbsentFromAssignedJobsSince)
		}
		if !reflect.DeepEqual(two.Job, jobEnded) || !two.AbsentFromAssignedJobsSince.Equal(moment) {
			s.Errorf("the job that ended is %+v, and its runner is counted no more since %s; want %+v and %s", two.Job, two.AbsentFromAssignedJobsSince, jobEnded, moment)
		}
	})
}

// TestAMessageWithNoNumberKeepsTheLast, with the moment at which it was told.
func TestAMessageWithNoNumberKeepsTheLast(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.must(s.keeps(of, githubactions.Update{ID: 1, Assigned: 2, Counted: true}))
		before := s.knows(of)
		s.pass(time.Minute)
		s.must(s.keeps(of, githubactions.Update{ID: 2}))
		if now := s.knows(of); !reflect.DeepEqual(now, before) || now.Set.AssignedJobs != 2 {
			s.Errorf("the store has %+v; want %+v", now, before)
		}
	})
}

// TestAMessageMayComeAgain: a controller that is killed before GitHub forgets a message hears it
// once more. A runner that had its job then is stopped as long after the first time.
func TestAMessageMayComeAgain(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.adds(of, "one", "two")
		u := githubactions.Update{ID: 1, Assigned: 1, Counted: true, Started: []githubactions.Job{startOf("one"), startOf("two")}, Completed: []githubactions.Job{endOf("two")}}
		s.must(s.keeps(of, u))
		before := s.knows(of).Runners
		s.store = s.store.Restart()
		s.pass(time.Minute)
		s.must(s.keeps(of, u))
		if now := s.knows(of).Runners; !reflect.DeepEqual(now, before) || !reflect.DeepEqual(now["two"].Job, jobEnded) {
			s.Errorf("the runners are now %+v; want %+v", now, before)
		}
	})
}

// TestWhatTheStoreRefusesOfAMessageIsTold, and the rest of it is kept.
func TestWhatTheStoreRefusesOfAMessageIsTold(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.adds(of, "one")
		if err := s.keeps(of, githubactions.Update{ID: 1, Assigned: -1, Counted: true, Completed: []githubactions.Job{endOf("one")}}); err == nil {
			s.Error("a number that cannot be is told by nobody")
		}
		if r := s.knows(of).Runners["one"]; !reflect.DeepEqual(r.Job, jobEnded) {
			s.Errorf("the runner is %+v; want its job as %+v", r, jobEnded)
		}
		gone, what := set{id: of.id + 100}, "-1 assigned jobs"
		if err := s.keeps(gone, githubactions.Update{ID: 1, Assigned: 1, Counted: true}); !errors.Is(err, state.ErrNotFound) {
			s.Errorf("of a set that is not there it says %v; want %v", err, state.ErrNotFound)
		}
		if err := s.keeps(gone, githubactions.Update{ID: 1, Assigned: -1, Counted: true, Started: []githubactions.Job{startOf("one")}}); !errors.Is(err, state.ErrNotFound) || !strings.Contains(err.Error(), what) {
			s.Errorf("of two parts that were refused it says %v; want %v and %q", err, state.ErrNotFound, what)
		}
	})
}

// TestAPassSaysHowItsSessionGoes: only an answer is a contact, whatever failed after it, and only
// one with nothing wrong ends what is.
func TestAPassSaysHowItsSessionGoes(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of, messages, broken := s.set("linux"), Messages{s.store.Store}, errors.New("the disk fails")
		start := time.Now()
		for i, step := range []struct {
			pass    listen.Pass
			contact int // these two are the minute of one of the steps
			why     string
			changed int
		}{
			{listen.Pass{Open: true, Heard: true, Failed: broken}, 0, "the disk fails", 0},
			{listen.Pass{Open: true, Failed: githubactions.ErrNoAnswer}, 0, githubactions.ErrNoAnswer.Error(), 0},
			{listen.Pass{Open: true}, 0, githubactions.ErrNoAnswer.Error(), 0},
			{listen.Pass{}, 0, githubactions.ErrNoAnswer.Error(), 0},
			{listen.Pass{Open: true, Heard: true}, 4, "", 4},
			{listen.Pass{Open: true, Heard: true}, 5, "", 4},
		} {
			s.must(messages.Beat(s.Context(), of.id, step.pass))
			at := func(minute int) time.Time {
				return start.Add(time.Duration(minute) * time.Minute).UTC().Truncate(time.Millisecond)
			}
			have := s.knows(of).Set
			if !have.LastContactAt.Equal(at(step.contact)) || have.SessionError != step.why || !have.SessionChangedAt.Equal(at(step.changed)) {
				s.Errorf("after pass %d, %+v, the last contact is of %s and it says %q since %s; want %s, %q and %s",
					i, step.pass, have.LastContactAt, have.SessionError, have.SessionChangedAt, at(step.contact), step.why, at(step.changed))
			}
			s.pass(time.Minute)
		}
		for _, p := range []listen.Pass{{Heard: true}, {Failed: githubactions.ErrNoAnswer}} {
			s.store.Break(statetest.Writes, statetest.Times(1, broken))
			if err := messages.Beat(s.Context(), of.id, p); !errors.Is(err, broken) {
				s.Errorf("%+v, which is not kept, says %v; want %v", p, err, broken)
			}
		}
	})
}

// listens has a set heard, with room for one job, until what it gives is called.
func (s *stand) listens(of set) (leave func()) {
	messages, stop, over := Messages{s.store.Store}, make(chan struct{}), make(chan error, 1)
	loop := listen.Loop{
		Open: func(ctx context.Context, _ error) (listen.Session, error) {
			return of.client.OpenSession(ctx, int(of.githubID), "test")
		},
		Room:  func() (int, <-chan struct{}) { return 1, nil },
		Taken: func(int, bool) {},
		Keep: func(ctx context.Context, u githubactions.Update) error {
			<-time.After(time.Millisecond) // In a bubble no time goes by itself, and on a machine some always does.
			return messages.Keep(ctx, of.id, u)
		},
		Beat: func(ctx context.Context, p listen.Pass) {
			if err := messages.Beat(ctx, of.id, p); err != nil {
				s.log.Warn("how the session goes is not written down", "error", err)
			}
		},
		Log: s.log,
	}
	go func() { over <- loop.Run(s.Context(), stop) }()
	return func() {
		s.Helper()
		close(stop)
		s.must(<-over)
	}
}

// tells is a GitHub that tells at once what becomes of a job.
func tells(b *simulator.Behavior) { b.Started, b.Completed = simulator.AtOnce, simulator.AtOnce }

// TestTheStoreFollowsAJobOfGitHub from its start to its end, and the runner that goes on after
// it is stopped in its time.
func TestTheStoreFollowsAJobOfGitHub(t *testing.T) {
	t.Parallel()
	play(t, tells, func(s *stand) {
		s.stays = time.Hour
		of := s.set("linux")
		leave := s.listens(of)
		c := s.control(of, new(runners.Hold), day)
		c.keep()
		s.pass(time.Second)
		s.github.Queue(simulator.Job{Repository: repository, Labels: []string{"linux"}, Lasts: 10 * time.Minute})
		s.pass(time.Second)
		if now := s.knows(of).Set; now.AssignedJobs != 1 {
			s.Errorf("with a job that waits the set has %d", now.AssignedJobs)
		}
		c.start(runners.Job)
		s.pass(5 * time.Minute)
		now := s.knows(of)
		if r := now.Runners["runner-1"]; r.Job.Repository != repository || r.Job.Name == "" || r.Job.RunID == 0 || r.Job.Result != "" || !r.AbsentFromAssignedJobsSince.IsZero() {
			s.Errorf("in its job the runner is %+v", r)
		}
		if silent := time.Since(now.Set.LastContactAt); silent > time.Minute || now.Set.Labels[0].LastRequestedAt.IsZero() {
			s.Errorf("GitHub was last heard %s ago, and the set is %+v", silent, now.Set)
		}
		s.pass(10 * time.Minute)
		now = s.knows(of)
		if r := now.Runners["runner-1"]; now.Set.AssignedJobs != 0 || r.Job.Result != simulator.Succeeded || r.AbsentFromAssignedJobsSince.IsZero() {
			s.Errorf("after its job the runner is %+v, and the set has %d jobs", r, now.Set.AssignedJobs)
		}
		s.pass(10 * time.Minute)
		leave()
		c.stop()
		s.quiet()
	})
}

// TestTheLogSaysWhoKeepsTheStore from a message. The store waits for another program and then
// tells of it, so whoever listens has to wait longer.
func TestTheLogSaysWhoKeepsTheStore(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		leave := s.listens(of)
		s.pass(time.Second)
		mend := s.store.Break(statetest.Writes, statetest.Never())
		s.github.Queue(simulator.Job{Repository: repository, Labels: []string{"linux"}})
		s.pass(20 * time.Second)
		mend()
		told := false
		for line := range strings.Lines(s.logged()) {
			told = told || strings.Contains(line, "not heard as it should be") && strings.Contains(line, "another program has been writing in the state")
		}
		if !told {
			s.Errorf("the log is %s", s.logged())
		}
		leave()
	})
}

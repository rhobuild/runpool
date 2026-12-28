// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
)

// TestEachJobOfAMessageIsKept: several start and end in one, and one that was taken back is before
// those that ended.
func TestEachJobOfAMessageIsKept(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.adds(of, "one", "two", "three", "four", "back")
		back := endOf("back")
		back.Finished = time.Time{}
		s.must(s.keeps(of, githubactions.Update{ID: 1, Assigned: 3, Counted: true,
			Started: []githubactions.Job{startOf("one"), startOf("two")}, Completed: []githubactions.Job{back, endOf("three"), endOf("four")}}))
		now := s.knows(of).Runners
		for name, want := range map[string]struct{ named, over bool }{
			"one": {true, false}, "two": {true, false}, "three": {true, true}, "four": {true, true}, "back": {false, false},
		} {
			if r := now[name]; (r.Job.Name != "") != want.named || r.AbsentFromAssignedJobsSince.IsZero() == want.over {
				s.Errorf("the runner %s is %+v; want one with a job: %t, that is over: %t", name, r, want.named, want.over)
			}
		}
	})
}

// TestALabelIsAskedForAsItsJobIsQueued: an operator reads there whether anybody still asks for a
// word, and GitHub tells of a job again when it ends, hours later. The start may be lost.
func TestALabelIsAskedForAsItsJobIsQueued(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.adds(of, "one", "two")
		first, second := startOf("one"), startOf("two")
		first.Queued = time.Now().UTC().Truncate(time.Millisecond)
		says := func(what string, want time.Time) {
			s.Helper()
			if at := s.knows(of).Set.Labels[0].LastRequestedAt; !at.Equal(want) {
				s.Errorf("%s its label was last asked for at %s; want %s", what, at, want)
			}
		}
		s.pass(time.Minute)
		s.must(s.keeps(of, githubactions.Update{ID: 1, Started: []githubactions.Job{first}}))
		says("as a job starts", first.Queued)
		s.pass(8 * time.Hour)
		first.Finished = time.Now()
		s.must(s.keeps(of, githubactions.Update{ID: 2, Completed: []githubactions.Job{first}}))
		says("as it ends", first.Queued)
		second.Queued, second.Finished = first.Queued.Add(time.Hour), time.Now()
		second.Labels = append([]string{"other"}, second.Labels...)
		s.must(s.keeps(of, githubactions.Update{ID: 3, Completed: []githubactions.Job{first, second}}))
		says("as one ends whose start was lost", second.Queued)
	})
}

// TestAJobOfNoRunnerOfTheSetStopsNothing: GitHub may tell of a runner that is forgotten, and of
// one that another controller had. That is no failure, and all the rest is kept.
func TestAJobOfNoRunnerOfTheSetStopsNothing(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of, other := s.set("linux"), s.set("large")
		s.adds(of, "one")
		s.adds(other, "of another set")
		before := s.knows(other)
		s.must(s.keeps(of, githubactions.Update{ID: 1, Assigned: 3, Counted: true,
			Started:   []githubactions.Job{startOf("nobody"), startOf(""), startOf("of another set")},
			Completed: []githubactions.Job{endOf("nobody"), endOf(""), endOf("of another set"), endOf("one")}}))
		if now := s.knows(of); now.Set.AssignedJobs != 3 || !reflect.DeepEqual(now.Runners["one"].Job, jobEnded) {
			s.Errorf("the store has %+v; want three jobs, and the one that ended", now)
		}
		if now := s.knows(other); !reflect.DeepEqual(now, before) {
			s.Errorf("the other set is now %+v; want %+v", now, before)
		}
	})
}

// TestAJobThatWasTakenBackEndsNobody. Its message is that of a job that ended, with no time of
// its end, and the runner that was started for it takes the next one.
func TestAJobThatWasTakenBackEndsNobody(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		of := s.set("linux")
		s.adds(of, "one")
		before := s.knows(of).Runners
		back := endOf("one")
		back.Finished = time.Time{}
		s.must(s.keeps(of, githubactions.Update{ID: 1, Completed: []githubactions.Job{back, startOf("")}}))
		now := s.knows(of)
		if !reflect.DeepEqual(now.Runners, before) {
			s.Errorf("the runners are now %+v; want %+v", now.Runners, before)
		}
		if now.Set.Labels[0].LastRequestedAt.IsZero() {
			s.Error("nobody asked for the label of a job that was taken back")
		}
	})
}

// TestTheMessagesOfAJobMayComeInAnyOrder, and both in one.
func TestTheMessagesOfAJobMayComeInAnyOrder(t *testing.T) {
	t.Parallel()
	start := func() githubactions.Update { return githubactions.Update{Started: []githubactions.Job{startOf("one")}} }
	end := func() githubactions.Update { return githubactions.Update{Completed: []githubactions.Job{endOf("one")}} }
	both := func() githubactions.Update {
		return githubactions.Update{Started: start().Started, Completed: end().Completed}
	}
	for name, messages := range map[string][]func() githubactions.Update{
		"in turn": {start, end}, "the start late": {end, start}, "in one": {both}, "the start again": {both, start}, "the end alone": {end},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				of := s.set("linux")
				s.adds(of, "one")
				for _, u := range messages {
					s.must(s.keeps(of, u()))
				}
				if r := s.knows(of).Runners["one"]; !reflect.DeepEqual(r.Job, jobEnded) || r.AbsentFromAssignedJobsSince.IsZero() {
					s.Errorf("the runner is %+v; want its job as %+v, and over", r, jobEnded)
				}
			})
		})
	}
}

// TestAnEndIsKeptWhateverItsJobSays: whoever may push to a repository writes most of it, and
// GitHub the rest. A runner whose job ended would be counted for ever if one of them could
// hinder it.
func TestAnEndIsKeptWhateverItsJobSays(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 1<<20)
	for name, says := range map[string]func(j *githubactions.Job){
		"nothing": func(j *githubactions.Job) { *j = githubactions.Job{Runner: j.Runner, Finished: j.Finished} },
		"very much": func(j *githubactions.Job) {
			j.Owner, j.Repository, j.Name, j.Result, j.Labels = long, long, long, long, []string{long, long}
		},
		"what is no text": func(j *githubactions.Job) {
			j.Owner, j.Name, j.Result, j.Labels = "\xff", "\xff", "\xff", []string{"\xff", ""}
		},
		"a result nobody knows": func(j *githubactions.Job) { j.Result = "abandoned" },
		"another year":          func(j *githubactions.Job) { j.Finished = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC) },
		"a run of no number":    func(j *githubactions.Job) { j.Run = -1 },
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(s *stand) {
				of := s.set("linux")
				s.adds(of, "one")
				j := endOf("one")
				says(&j)
				s.must(s.keeps(of, githubactions.Update{ID: 1, Completed: []githubactions.Job{j}}))
				r := s.knows(of).Runners["one"]
				if !r.AbsentFromAssignedJobsSince.Equal(time.Now().UTC().Truncate(time.Millisecond)) {
					s.Errorf("the runner is counted no more since %s; want now", r.AbsentFromAssignedJobsSince)
				}
				if name == "nothing" && r.Job.Repository != "" {
					s.Errorf("of a job of which nothing is said the repository is %q", r.Job.Repository)
				}
			})
		})
	}
}

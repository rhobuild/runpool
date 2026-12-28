// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// completes is of a runner of the first set, as that of forJob is.
func completes(name string, job Job) func(*Tx) error {
	return func(tx *Tx) error { return tx.RecordJobCompleted(1, name, job) }
}

func uncounts(set int64, before time.Time) func(*Tx) error {
	return func(tx *Tx) error { return tx.RecordJobsUncounted(set, before) }
}

// TestAJobIsKeptWhateverOrderItsMessagesHave: GitHub may lose the first one, or
// give it after the second.
func TestAJobIsKeptWhateverOrderItsMessagesHave(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := serving(t.T)
		update(t.T, s, inOrder(works("a runner", 1), works("another", 2)))
		want, other := runners(t.T, s)[0], runners(t.T, s)[1]
		job := Job{Repository: "example/app", Name: "test", RunID: 123, Labels: []string{"gpu"}}
		over := job
		over.Result = "succeeded"
		t.pass(time.Minute)
		update(t.T, s, completes("a runner", over))
		want.Job, want.AbsentFromAssignedJobsSince = over, now()
		same(t.T, "a job that is over, of a runner that is not", runners(t.T, s)[0], want)
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.RecordJobStarted(1, "a runner", job) })
		same(t.T, "a start that comes late", runners(t.T, s)[0], want)
		update(t.T, s, completes("a runner", over))
		same(t.T, "an end that comes twice", runners(t.T, s)[0], want)
		update(t.T, s, finishes(1, End{NoJob: true}))
		want.State, want.FinishedAt = RunnerFinished, now()
		same(t.T, "the runner finishes", runners(t.T, s)[0], want)
		same(t.T, "the other runner", runners(t.T, s)[1], other)
	})
}

// TestTheJobOfARunnerIsTheOneThatEnded: the one that was told to start may have been taken back
// before it ran, and the start of the next be lost.
func TestTheJobOfARunnerIsTheOneThatEnded(t *testing.T) {
	s, ended := serving(t), Job{Repository: "example/app", Name: "next", RunID: 124, Labels: []string{"gpu"}, Result: "failed"}
	update(t, s, inOrder(works("a runner", 1),
		func(tx *Tx) error {
			return tx.RecordJobStarted(1, "a runner", Job{Repository: "example/lib", Name: "first", RunID: 123})
		},
		completes("a runner", ended)))
	same(t, "the job", runners(t, s)[0].Job, ended)
}

// TestAMessageOfAnotherSetChangesNoRunner: by it the count of the set of that runner would have
// one fewer, and the runner would be stopped in the middle of its job.
func TestAMessageOfAnotherSetChangesNoRunner(t *testing.T) {
	s := serving(t)
	update(t, s, inOrder(adds(but(func(n *NewScaleSet) { n.Profile = "large" })), works("a runner", 1)))
	before := runners(t, s)
	for name, do := range map[string]func(*Tx) error{
		"started":   func(tx *Tx) error { return tx.RecordJobStarted(2, "a runner", Job{Name: "test"}) },
		"completed": func(tx *Tx) error { return tx.RecordJobCompleted(2, "a runner", Job{Name: "test"}) },
		"of no set": func(tx *Tx) error { return tx.RecordJobCompleted(0, "a runner", Job{Name: "test"}) },
	} {
		update(t, s, func(tx *Tx) error { // the change goes on
			if err := do(tx); !errors.Is(err, ErrNotFound) {
				t.Errorf("%s: %v; want %v", name, err, ErrNotFound)
			}
			return nil
		})
		same(t, name, runners(t, s), before)
	}
}

// TestTheWordsOfAJobAreHeldToALimit: whoever may push to a repository writes
// them.
func TestTheWordsOfAJobAreHeldToALimit(t *testing.T) {
	s, long := serving(t), strings.Repeat("a", textLimit+1)
	update(t, s, inOrder(works("a runner", 1), completes("a runner", Job{Repository: long, Name: long, Result: long, Labels: append([]string{"\xff"}, slices.Repeat([]string{"gpu"}, textLimit)...)}),
		func(tx *Tx) error { return tx.SetGatewayError(1, long, now()) }, finishes(1, End{StopReason: long})))
	r := keptRunner(t, s, 1)
	for name, text := range map[string]string{
		"repository": r.Job.Repository, "name": r.Job.Name, "result": r.Job.Result, "stop reason": r.StopReason, "gateway error": r.GatewayError,
	} {
		if len(text) != textLimit {
			t.Errorf("the %s has %d bytes; want %d", name, len(text), textLimit)
		}
	}
	// The first is no text, and the mark in its place is as long as the others.
	if have := r.Job.Labels; len(have) != textLimit/len("gpu,") || have[0] != "\uFFFD" || have[1] != "gpu" {
		t.Errorf("it keeps %d labels, and first %q; want %d", len(have), have[:2], textLimit/len("gpu,"))
	}
}

// TestTheNamesInsideAJobAreOfTheForm: a store that a former version wrote is read
// by these names, so another name, or one more, needs a new form.
func TestTheNamesInsideAJobAreOfTheForm(t *testing.T) {
	s := serving(t)
	update(t, s, inOrder(works("a runner", 1), completes("a runner", Job{Repository: "example/app", Name: "test", RunID: 1, Labels: []string{"gpu"}, Result: "failed"})))
	var have string
	if err := s.db.QueryRow("SELECT job_json FROM runners").Scan(&have); err != nil {
		t.Fatal(err)
	}
	same(t, "the job", have, `{"repository":"example/app","name":"test","runID":1,"labels":["gpu"],"result":"failed"}`)
	if _, err := s.db.Exec(`UPDATE runners SET job_json = '{"team":"a"}'`); err != nil {
		t.Fatal(err)
	}
	if err := s.View(t.Context(), func(v *View) error {
		all, err := v.Runners()
		if err == nil || all != nil {
			t.Errorf("with another name in one of them the runners are %+v, and %v", all, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// TestARunnerThatFinishedStillCounts until its job is named or a later number of its
// scale set comes: only then is it known that the assigned jobs of the set have none
// of it.
func TestARunnerThatFinishedStillCounts(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := serving(t.T)
		update(t.T, s, inOrder(adds(but(func(n *NewScaleSet) { n.Profile = "large" })),
			works("finished", 1), works("removed", 2), works("named", 3), works("at work", 4), starts(func() NewRunner {
				n := forJob("of another set")
				n.ScaleSetID = 2
				return n
			}()), provisions(5), registers(5)))
		t.pass(time.Minute) // the moment asked for is of their end, and not of their registration
		update(t.T, s, inOrder(finishes(1, End{}), finishes(2, End{}), removes(2), finishes(3, End{}), completes("named", Job{}), finishes(5, End{})))
		finished := now()
		uncounted := func(when string, want ...int64) {
			t.Helper()
			var have []int64
			for id := int64(1); id <= 5; id++ {
				if !keptRunner(t.T, s, id).AbsentFromAssignedJobsSince.IsZero() {
					have = append(have, id)
				}
			}
			same(t.T, when, have, want)
		}
		uncounted("at their end", 3)
		t.pass(time.Minute)
		update(t.T, s, uncounts(1, finished))
		uncounted("with those that finished before that moment", 3)
		update(t.T, s, uncounts(1, finished.Add(time.Millisecond)))
		uncounted("with those that finished by then", 1, 2, 3)
		same(t.T, "since when it is counted no more", keptRunner(t.T, s, 1).AbsentFromAssignedJobsSince, now())
		if first := keptRunner(t.T, s, 3).AbsentFromAssignedJobsSince; first != finished {
			t.Errorf("the one that was named was counted no more since %s, and then since %s", finished, first)
		}
		update(t.T, s, uncounts(2, now()))
		uncounted("with the other set", 1, 2, 3, 5)
	})
}

// TestWhatIsOverIsToldNoMore: a runner is over when it is removed, GitHub counts its
// job no more and has no such runner, in any order.
func TestWhatIsOverIsToldNoMore(t *testing.T) {
	last := map[string]func(*Tx) error{"removed": removes(1), "uncounted": completes("a runner", Job{}), "absent": isAbsent(1)}
	for name, step := range last {
		s := serving(t)
		update(t, s, inOrder(works("a runner", 1), finishes(1, End{})))
		for other, do := range last {
			if other != name {
				update(t, s, do)
			}
		}
		if have := runners(t, s); len(have) != 1 {
			t.Errorf("before it is %s, there are %d", name, len(have))
		}
		update(t, s, step)
		if have := runners(t, s); len(have) != 0 {
			t.Errorf("once it is %s too, there are %+v", name, have)
		}
	}
}

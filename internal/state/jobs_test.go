// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func completes(name string, job Job) func(*Tx) error {
	return func(tx *Tx) error { return tx.RecordJobCompleted(name, job) }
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
		update(t.T, s, func(tx *Tx) error { return tx.RecordJobStarted("a runner", job) })
		same(t.T, "a start that comes late", runners(t.T, s)[0], want)
		update(t.T, s, completes("a runner", over))
		same(t.T, "an end that comes twice", runners(t.T, s)[0], want)
		update(t.T, s, finishes(1, End{NoJob: true}))
		want.State, want.FinishedAt = RunnerFinished, now()
		same(t.T, "the runner finishes", runners(t.T, s)[0], want)
		same(t.T, "the other runner", runners(t.T, s)[1], other)
	})
}

// TestTheWordsOfAJobAreHeldToALimit: whoever may push to a repository writes
// them.
func TestTheWordsOfAJobAreHeldToALimit(t *testing.T) {
	s, long := serving(t), strings.Repeat("a", textLimit+1)
	update(t, s, inOrder(works("a runner", 1), completes("a runner", Job{Repository: long, Name: long, Result: long, Labels: slices.Repeat([]string{"gpu"}, textLimit)}),
		func(tx *Tx) error { return tx.SetGatewayError(1, long) }, finishes(1, End{StopReason: long})))
	r := keptRunner(t, s, 1)
	for name, text := range map[string]string{
		"repository": r.Job.Repository, "name": r.Job.Name, "result": r.Job.Result, "stop reason": r.StopReason, "gateway error": r.GatewayError,
	} {
		if len(text) != textLimit {
			t.Errorf("the %s has %d bytes; want %d", name, len(text), textLimit)
		}
	}
	if have := len(r.Job.Labels); have != textLimit/len("gpu,") {
		t.Errorf("it keeps %d labels; want %d", have, textLimit/len("gpu,"))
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

// TestASetIsDeletedAfterItsRunners: with no set nobody could ask GitHub for one of
// them, and no message would ever say that its job is counted no more.
func TestASetIsDeletedAfterItsRunners(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := serving(t.T)
		of2 := forJob("of another set")
		of2.ScaleSetID = 2
		update(t.T, s, inOrder(adds(but(func(n *NewScaleSet) { n.Profile = "large" })), starts(of2), provisions(1), registers(1), finishes(1, End{}),
			starts(forJob("a runner")), provisions(2), registers(2), retires))
		for _, step := range []func(*Tx) error{finishes(2, End{}), isAbsent(2), removes(2)} {
			before := runners(t.T, s)
			update(t.T, s, func(tx *Tx) error { // the change goes on
				wants(t.T, tx.ForgetScaleSet(1), ErrWrongState)
				return nil
			})
			same(t.T, "the runners of a set that is not deleted", runners(t.T, s), before)
			update(t.T, s, step)
		}
		other, want := keptRunner(t.T, s, 1), keptRunner(t.T, s, 2)
		t.pass(time.Minute)
		update(t.T, s, deletes)
		want.AbsentFromAssignedJobsSince = now() // and it is still known whose it was
		same(t.T, "its runner", keptRunner(t.T, s, 2), want)
		same(t.T, "the runner of the other set", keptRunner(t.T, s, 1), other)
		if have := sets(t.T, s); len(have) != 1 || have[0].ID != 2 {
			t.Errorf("the sets are %+v; want the other alone", have)
		}
	})
}

// TestASetWaitsForGitHubToo: its runner is removed here, and GitHub may still have
// it.
func TestASetWaitsForGitHubToo(t *testing.T) {
	s := serving(t)
	update(t, s, inOrder(works("a runner", 1), finishes(1, End{}), removes(1), retires))
	update(t, s, func(tx *Tx) error { wants(t, tx.ForgetScaleSet(1), ErrWrongState); return nil })
	update(t, s, inOrder(isAbsent(1), deletes))
}

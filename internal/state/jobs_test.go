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
	return func(tx *Tx) error { return tx.JobCompleted(name, job) }
}

func settles(set int64, before time.Time) func(*Tx) error {
	return func(tx *Tx) error { return tx.Settle(set, before) }
}

// TestAJobIsKeptWhateverOrderItsMessagesHave: GitHub may lose the first one, or
// give it after the second.
func TestAJobIsKeptWhateverOrderItsMessagesHave(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := serving(t.T)
		update(t.T, s, inOrder(works("a runner", 1), works("another", 2)))
		want, other := runners(t.T, s)[0], runners(t.T, s)[1]
		job := Job{Repository: "example/app", Name: "test", Run: 123, Labels: []string{"gpu"}}
		over := job
		over.Result = "succeeded"
		t.pass(time.Minute)
		update(t.T, s, completes("a runner", over))
		want.Job, want.Settled = over, now()
		same(t.T, "a job that is over, of a runner that is not", runners(t.T, s)[0], want)
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error { return tx.JobStarted("a runner", job) })
		same(t.T, "a start that comes late", runners(t.T, s)[0], want)
		update(t.T, s, completes("a runner", over))
		same(t.T, "an end that comes twice", runners(t.T, s)[0], want)
		update(t.T, s, ends(1, End{NoJob: true}))
		want.State, want.Ended = RunnerEnded, now()
		same(t.T, "the runner ends", runners(t.T, s)[0], want)
		same(t.T, "the other runner", runners(t.T, s)[1], other)
	})
}

// TestTheWordsOfAJobAreHeldToALimit: whoever may push to a repository writes
// them.
func TestTheWordsOfAJobAreHeldToALimit(t *testing.T) {
	s, long := serving(t), strings.Repeat("a", textLimit+1)
	update(t, s, inOrder(works("a runner", 1), completes("a runner", Job{Repository: long, Name: long, Result: long, Labels: slices.Repeat([]string{"gpu"}, textLimit)}),
		func(tx *Tx) error { return tx.GatewayFailed(1, long) }, ends(1, End{Outcome: long})))
	r := keptRunner(t, s, 1)
	for name, text := range map[string]string{
		"repository": r.Job.Repository, "name": r.Job.Name, "result": r.Job.Result, "outcome": r.Outcome, "gateway": r.GatewayError,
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
	update(t, s, inOrder(works("a runner", 1), completes("a runner", Job{Repository: "example/app", Name: "test", Run: 1, Labels: []string{"gpu"}, Result: "failed"})))
	var have string
	if err := s.db.QueryRow("SELECT job_json FROM runners").Scan(&have); err != nil {
		t.Fatal(err)
	}
	same(t, "the job", have, `{"repository":"example/app","name":"test","run":1,"labels":["gpu"],"result":"failed"}`)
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

// TestARunnerThatEndedStillCounts until its job is named or its set settled: only
// then is it known that GitHub's number has the job no more.
func TestARunnerThatEndedStillCounts(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := serving(t.T)
		update(t.T, s, inOrder(adds(but(func(n *NewSet) { n.Profile = "large" })),
			works("ended", 1), works("gone", 2), works("named", 3), works("at work", 4), starts(func() NewRunner {
				n := forJob("of another set")
				n.Set = 2
				return n
			}()), readies(5), orders(5)))
		update(t.T, s, inOrder(ends(1, End{}), ends(2, End{}), goes(2), ends(3, End{}), completes("named", Job{}), ends(5, End{})))
		ended := now()
		settled := func(when string, want ...int64) {
			t.Helper()
			var have []int64
			for id := int64(1); id <= 5; id++ {
				if !keptRunner(t.T, s, id).Settled.IsZero() {
					have = append(have, id)
				}
			}
			same(t.T, when, have, want)
		}
		settled("at their end", 3)
		t.pass(time.Minute)
		update(t.T, s, settles(1, ended))
		settled("with those that ended before that moment", 3)
		update(t.T, s, settles(1, ended.Add(time.Millisecond)))
		settled("with those that ended by then", 1, 2, 3)
		same(t.T, "since when it is settled", keptRunner(t.T, s, 1).Settled, now())
		if first := keptRunner(t.T, s, 3).Settled; first != ended {
			t.Errorf("the one that was named settled at %s, and then at %s", ended, first)
		}
		update(t.T, s, settles(2, now()))
		settled("with the other set", 1, 2, 3, 5)
	})
}

// TestWhatIsOverIsToldNoMore: a runner is over when it is gone, settled, and has
// left, in any order.
func TestWhatIsOverIsToldNoMore(t *testing.T) {
	last := map[string]func(*Tx) error{"gone": goes(1), "settled": completes("a runner", Job{}), "left": leaves(1)}
	for name, step := range last {
		s := serving(t)
		update(t, s, inOrder(works("a runner", 1), ends(1, End{})))
		for other, do := range last {
			if other != name {
				update(t, s, do)
			}
		}
		if have := runners(t, s); len(have) != 1 {
			t.Errorf("before it has %s, there are %d", name, len(have))
		}
		update(t, s, step)
		if have := runners(t, s); len(have) != 0 {
			t.Errorf("once it has %s too, there are %+v", name, have)
		}
	}
}

// TestASetIsDeletedAfterItsRunners: with no set nobody could ask GitHub for one of
// them, and no message would ever settle it.
func TestASetIsDeletedAfterItsRunners(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := serving(t.T)
		of2 := forJob("of another set")
		of2.Set = 2
		update(t.T, s, inOrder(adds(but(func(n *NewSet) { n.Profile = "large" })), starts(of2), readies(1), orders(1), ends(1, End{}),
			starts(forJob("a runner")), readies(2), orders(2), retires))
		for _, step := range []func(*Tx) error{ends(2, End{}), leaves(2), goes(2)} {
			before := runners(t.T, s)
			update(t.T, s, func(tx *Tx) error { // the change goes on
				wants(t.T, tx.DeleteSet(1), ErrWrongState)
				return nil
			})
			same(t.T, "the runners of a set that is not deleted", runners(t.T, s), before)
			update(t.T, s, step)
		}
		other, want := keptRunner(t.T, s, 1), keptRunner(t.T, s, 2)
		t.pass(time.Minute)
		update(t.T, s, deletes)
		want.Settled = now() // and it is still known whose it was
		same(t.T, "its runner", keptRunner(t.T, s, 2), want)
		same(t.T, "the runner of the other set", keptRunner(t.T, s, 1), other)
		if have := sets(t.T, s); len(have) != 1 || have[0].ID != 2 {
			t.Errorf("the sets are %+v; want the other alone", have)
		}
	})
}

// TestASetWaitsForGitHubToo: its runner is gone here, and GitHub may still have it.
func TestASetWaitsForGitHubToo(t *testing.T) {
	s := serving(t)
	update(t, s, inOrder(works("a runner", 1), ends(1, End{}), goes(1), retires))
	update(t, s, func(tx *Tx) error { wants(t, tx.DeleteSet(1), ErrWrongState); return nil })
	update(t, s, inOrder(leaves(1), deletes))
}

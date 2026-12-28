// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"testing"
	"time"
)

// TestTwoSetsServeWhileTheLabelsChange: the labels of a set are fixed when it is
// made. The former ones may come back while their set is still retiring, with the id
// that it has at GitHub until it is deleted.
func TestTwoSetsServeWhileTheLabelsChange(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(adds(wanted), made(7)))
	other := but(func(n *NewScaleSet) { n.Labels = []string{"linux"} })
	second := ensures(t, s, other)
	update(t, s, func(tx *Tx) error { return tx.MarkScaleSetServing(second.ID, 8) })
	have := sets(t, s)
	if len(have) != 2 || have[0].State != ScaleSetServing || have[1].State != ScaleSetServing {
		t.Fatalf("the sets are %+v; want both to serve", have)
	}
	update(t, s, retires)
	third := ensures(t, s, wanted)
	have = sets(t, s)
	if len(have) != 3 || have[0].State != ScaleSetRetiring || third.ID != 3 || third.State != ScaleSetCreating || third.GitHubID != 0 {
		t.Errorf("the sets are %+v; want another beside the one that is retiring", have)
	}
	serves := func(tx *Tx) error { return tx.MarkScaleSetServing(third.ID, 7) }
	update(t, s, func(tx *Tx) error { // the change goes on
		if err := serves(tx); err == nil || code(err) != 0 {
			t.Errorf("the id of the one that is retiring is given to another: %v", err)
		}
		return nil
	})
	same(t, "the sets, after it was refused", sets(t, s), have)
	update(t, s, inOrder(isRetired, serves))
	have = sets(t, s)
	if len(have) != 3 || have[0].State != ScaleSetRetired || have[2].State != ScaleSetServing || have[2].GitHubID != 7 {
		t.Errorf("once the first is retired the sets are %+v; want its id for the one that is wanted", have)
	}
}

// TestANameIsNeverGivenTwice: GitHub may still have the set of a row that is
// retired, or gone, and it would be found by the name of the next one.
func TestANameIsNeverGivenTwice(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(adds(wanted), retires, isRetired, adds(wanted)))
	if next := ensures(t, s, wanted); next.ID != 2 || next.Name != "standard.x64."+s.Instance()+"-2" {
		t.Errorf("the next one is %d, %s", next.ID, next.Name)
	}
	update(t, s, inOrder(func(tx *Tx) error { return tx.RetireScaleSet(2) }, func(tx *Tx) error { return tx.MarkScaleSetRetired(2) }, goesBy(0)))
	same(t, "the sets, once they are forgotten", len(sets(t, s)), 0)
	same(t, "and their target, in the same change", targetRows(t, s), 0)
	if next := ensures(t, s, wanted); next.ID != 3 {
		t.Errorf("the next one is %d, as one that is forgotten", next.ID)
	}
}

// TestASetIsRetiredAfterItsRunners: with no set nobody could ask GitHub for one of
// them, and no message would ever say that its job is counted no more.
func TestASetIsRetiredAfterItsRunners(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := serving(t.T)
		of2 := forJob("of another set")
		of2.ScaleSetID = 2
		update(t.T, s, inOrder(adds(but(func(n *NewScaleSet) { n.Profile = "large" })), starts(of2), provisions(1), registers(1), finishes(1, End{}),
			starts(forJob("a runner")), provisions(2), registers(2), retires))
		for _, step := range []func(*Tx) error{finishes(2, End{}), isAbsent(2), removes(2)} {
			before := runners(t.T, s)
			update(t.T, s, func(tx *Tx) error { // the change goes on
				wants(t.T, tx.MarkScaleSetRetired(1), ErrWrongState)
				return nil
			})
			same(t.T, "the runners of a set that is not retired", runners(t.T, s), before)
			update(t.T, s, step)
		}
		other, want := keptRunner(t.T, s, 1), keptRunner(t.T, s, 2)
		t.pass(time.Minute)
		update(t.T, s, isRetired)
		want.AbsentFromAssignedJobsSince = now() // and it is still known whose it was
		same(t.T, "its runner", keptRunner(t.T, s, 2), want)
		same(t.T, "the runner of the other set", keptRunner(t.T, s, 1), other)
		if have := sets(t.T, s); have[0].State != ScaleSetRetired || have[0].StateChangedAt != now() || have[1].State != ScaleSetCreating {
			t.Errorf("the sets are %+v; want the first retired, and the other as it was", have)
		}
	})
}

// TestASetWaitsForGitHubToo: its runner is removed here, and GitHub may still have
// it.
func TestASetWaitsForGitHubToo(t *testing.T) {
	s := serving(t)
	update(t, s, inOrder(works("a runner", 1), finishes(1, End{}), removes(1), retires))
	update(t, s, func(tx *Tx) error { wants(t, tx.MarkScaleSetRetired(1), ErrWrongState); return nil })
	update(t, s, inOrder(isAbsent(1), isRetired))
}

// TestAnUnreachableSetIsGivenUp: what was wrong with it is over with it, or whoever
// judges by a code would ask a person for what nobody can mend.
func TestAnUnreachableSetIsGivenUp(t *testing.T) {
	s := serving(t)
	update(t, s, inOrder(retires, errs("scale_set_orphaned", "GitHub does not know the target"), isRetired))
	have := sets(t, s)[0]
	if have.State != ScaleSetRetired || have.ErrorInfo != (ErrorInfo{}) || have.GitHubID != 7 {
		t.Errorf("it is %+v", have)
	}
}

// TestTheStartsOfASetEndWithIt: no other start comes, so none would ever end what
// they say. One that was under way may still fail while the set is retiring.
func TestTheStartsOfASetEndWithIt(t *testing.T) {
	s := serving(t)
	fails := func(tx *Tx) error {
		_, err := tx.RecordStartFailure(1, time.Hour)
		return errors.Join(err, tx.SetRunnerError(1, "GitHub answers 500", time.Hour), tx.SetSessionError(1, "no answer came"))
	}
	for _, step := range []func(*Tx) error{retires, isRetired} {
		update(t, s, inOrder(fails, step))
		have := sets(t, s)[0]
		if have.ConsecutiveStartFailures != 0 || !have.StartFailingSince.IsZero() || !have.StartRetryAt.IsZero() {
			t.Errorf("the set, %s, says %d failures since %s, and to wait until %s", have.State, have.ConsecutiveStartFailures, have.StartFailingSince, have.StartRetryAt)
		}
		if have.RunnerError != "" || !have.RunnerErrorSince.IsZero() || !have.RunnerErrorUntil.IsZero() {
			t.Errorf("the set, %s, says of its runners %q since %s until %s", have.State, have.RunnerError, have.RunnerErrorSince, have.RunnerErrorUntil)
		}
		// A session goes on until the last runner is over, to say that the set takes no more.
		if have.SessionError != "" && have.State == ScaleSetRetired {
			t.Errorf("the set, %s, says of its session %q", have.State, have.SessionError)
		}
	}
}

// TestNothingIsWrittenInARetiredSet, and no runner is made of it. What is wanted
// again is another one, also with the id that this one had at GitHub.
func TestNothingIsWrittenInARetiredSet(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := serving(t.T)
		update(t.T, s, inOrder(retires, isRetired))
		before := sets(t.T, s)
		t.pass(time.Minute) // what is written is seen by its moment
		for name, do := range map[string]func(*Tx) error{
			"a runner":                          starts(forJob("late")),
			"a probe":                           starts(NewRunner{Name: "late", Purpose: ForProbe, ScaleSetID: 1, ImageReference: java, ImageDigest: "1", Size: forJob("").Size}),
			"the jobs that are counted no more": uncounts(1, now()),
			"a contact":                         func(tx *Tx) error { return tx.RecordContact(1) },
			"a count":                           func(tx *Tx) error { return tx.RecordAssignedJobs(1, 2, now()) },
		} {
			update(t.T, s, func(tx *Tx) error { // the change goes on
				if err := do(tx); !errors.Is(err, ErrNotFound) {
					t.Errorf("%s: %v; want %v", name, err, ErrNotFound)
				}
				return nil
			})
		}
		same(t.T, "the set", sets(t.T, s), before)
		same(t.T, "the runners", len(runners(t.T, s)), 0)
		if again := ensures(t.T, s, wanted); again.ID != 2 || again.State != ScaleSetCreating {
			t.Errorf("what is wanted again is %+v", again)
		}
	})
}

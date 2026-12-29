// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// TestAStepOfASetOutOfItsPlaceChangesNothing: its change may go on, so what it
// wrote before it was refused would stay.
func TestAStepOfASetOutOfItsPlaceChangesNothing(t *testing.T) {
	inBubble(t, func(t bubble) {
		const none ScaleSetState = "not there"
		unserved := []ScaleSetState{ScaleSetCreating, ScaleSetFailed}
		wantedStill := append([]ScaleSetState{ScaleSetServing}, unserved...)
		known := append([]ScaleSetState{ScaleSetRetiring}, wantedStill...)
		stores := map[ScaleSetState]*Store{}
		for state, steps := range map[ScaleSetState]func(*Tx) error{
			none:             func(*Tx) error { return nil },
			ScaleSetRetired:  inOrder(adds(wanted), made(7), retires, isRetired),
			ScaleSetCreating: adds(wanted),
			ScaleSetServing:  inOrder(adds(wanted), made(7)),
			ScaleSetFailed:   inOrder(adds(wanted), failsSet("scale_set_refused", "another has its labels")),
			ScaleSetRetiring: inOrder(adds(wanted), made(7), retires),
		} {
			stores[state] = enter(t.T, Open, t.TempDir())
			update(t.T, stores[state], steps)
			if have := sets(t.T, stores[state]); state != none && have[0].State != state {
				t.Fatalf("the set is %s; want %s", have[0].State, state)
			}
		}
		t.pass(time.Minute) // a step that writes is seen by its moment
		undone := errors.New("the step was good")
		for name, step := range map[string]struct {
			do     func(*Tx) error
			states []ScaleSetState
		}{
			"serving":          {made(8), unserved},
			"failed":           {failsSet("scale_set_refused", ""), unserved},
			"made otherwise":   {failsMadeOtherwise(8, "scale_set_refused", ""), unserved},
			"error":            {errs("credential_refused", ""), []ScaleSetState{ScaleSetCreating, ScaleSetServing, ScaleSetRetiring}},
			"error cleared":    {clears, []ScaleSetState{ScaleSetCreating, ScaleSetServing, ScaleSetRetiring}},
			"retiring":         {retires, wantedStill},
			"retired":          {isRetired, []ScaleSetState{ScaleSetRetiring}},
			"contact":          {func(tx *Tx) error { return tx.RecordContact(1) }, known},
			"assigned jobs":    {func(tx *Tx) error { return tx.RecordAssignedJobs(1, 2, now()) }, known},
			"requested labels": {func(tx *Tx) error { return tx.RecordRequestedLabels(1, []string{"gpu"}, now()) }, known},
			"start failed":     {func(tx *Tx) error { _, err := tx.RecordStartFailure(1, time.Hour); return err }, known},
			"started":          {func(tx *Tx) error { return tx.RecordStart(1) }, known},
			"session failed":   {func(tx *Tx) error { return tx.SetSessionError(1, "no answer came") }, known},
			"runner in vain":   {func(tx *Tx) error { return tx.SetRunnerError(1, "GitHub answers 500", time.Hour) }, known},
		} {
			for state, s := range stores {
				before, want := sets(t.T, s), error(nil)
				if state == none || state == ScaleSetRetired {
					want = ErrNotFound
				} else if !slices.Contains(step.states, state) {
					want = ErrWrongState
				}
				var got error
				err := s.Update(t.Context(), func(tx *Tx) error {
					if got = step.do(tx); got == nil {
						return undone // the next step has the store as it was
					}
					return nil
				})
				if !errors.Is(got, want) || err != nil && !errors.Is(err, undone) {
					t.Errorf("%s, of one that is %s: %v, and its change %v; want %v", name, state, got, err, want)
				}
				same(t.T, fmt.Sprintf("%s, of one that is %s", name, state), sets(t.T, s), before)
			}
		}
	})
}

// TestAFailedSetServesAgain once nothing is in its way, and tells its reason no
// more.
func TestAFailedSetServesAgain(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, inOrder(adds(wanted), failsMadeOtherwise(7, "scale_set_refused", "another has its labels")))
		have := sets(t.T, s)[0]
		if have.State != ScaleSetFailed || have.Code != "scale_set_refused" || have.Message != "another has its labels" || have.GitHubID != 7 {
			t.Fatalf("it is %+v; want one that failed, and why", have)
		}
		same(t.T, "one that is still wanted", ensures(t.T, s, wanted), have)
		t.pass(time.Minute)
		update(t.T, s, made(9))
		have.State, have.StateChangedAt, have.GitHubID, have.ErrorInfo = ScaleSetServing, now(), 9, ErrorInfo{}
		same(t.T, "once GitHub has it", sets(t.T, s)[0], have)
	})
}

// TestAnErrorMovesNoSet: one that serves goes on serving what it can.
func TestAnErrorMovesNoSet(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, adds(wanted))
	for _, state := range []ScaleSetState{ScaleSetCreating, ScaleSetServing, ScaleSetRetiring} {
		switch state {
		case ScaleSetServing:
			update(t, s, made(7))
		case ScaleSetRetiring:
			update(t, s, retires)
		case ScaleSetCreating, ScaleSetFailed, ScaleSetRetired:
		}
		before := sets(t, s)[0]
		update(t, s, errs("credential_refused", "GitHub answers 401"))
		if have := sets(t, s)[0]; have.State != state || have.Code != "credential_refused" {
			t.Errorf("one that is %s is then %s, with %+v", state, have.State, have.ErrorInfo)
		}
		update(t, s, clears)
		same(t, fmt.Sprintf("one that is %s, once it is cleared", state), sets(t, s)[0], before)
	}
}

// TestAnErrorOfASetKeepsItsBeginning while it is told again, also when what it says
// changes, or when the set comes to fail for it. Its state has a moment of its own.
func TestAnErrorOfASetKeepsItsBeginning(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, adds(wanted))
		began := now()
		tells := func(do func(*Tx) error, want ErrorInfo) {
			t.Helper()
			update(t.T, s, do)
			same(t.T, "what is told", sets(t.T, s)[0].ErrorInfo, want)
			t.pass(time.Minute)
		}
		tells(errs("unreachable", "no answer"), ErrorInfo{"unreachable", "no answer", began})
		tells(errs("unreachable", "it answers 502"), ErrorInfo{"unreachable", "it answers 502", began})
		failed := now()
		tells(failsSet("unreachable", "for an hour"), ErrorInfo{"unreachable", "for an hour", began})
		second := now()
		tells(failsSet("scale_set_refused", ""), ErrorInfo{Code: "scale_set_refused", Since: second})
		tells(failsMadeOtherwise(9, "scale_set_refused", "one label"), ErrorInfo{"scale_set_refused", "one label", second})
		if have := sets(t.T, s)[0]; have.State != ScaleSetFailed || have.StateChangedAt != failed || have.GitHubID != 9 {
			t.Errorf("one that was made otherwise is %+v; want it to have failed at %s", have, failed)
		}
		if err := s.Update(t.Context(), failsMadeOtherwise(0, "scale_set_refused", "")); err == nil {
			t.Error("a set with no id was made")
		}
		tells(retires, ErrorInfo{})
		tells(errs("scale_set_refused", ""), ErrorInfo{Code: "scale_set_refused", Since: now()})
	})
}

// TestASetWithNoIDDoesNotServe: an answer that gives none does not say that
// GitHub has the set, and the name finds it again.
func TestASetWithNoIDDoesNotServe(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, adds(wanted))
	before := sets(t, s)
	update(t, s, func(tx *Tx) error {
		if made(0)(tx) == nil {
			t.Error("it serves with no id")
		}
		return nil
	})
	same(t, "the sets", sets(t, s), before)
}

// TestASetHasNoFailureOrErrorWithNoReason, or nothing would say why.
func TestASetHasNoFailureOrErrorWithNoReason(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(adds(wanted), made(7)))
	before := sets(t, s)
	for name, do := range map[string]func(*Tx) error{"failed": failsSet("", "a text"), "error": errs("", "a text"),
		"session": func(tx *Tx) error { return tx.SetSessionError(1, "") }, "runner": func(tx *Tx) error { return tx.SetRunnerError(1, "", time.Minute) }} {
		update(t, s, func(tx *Tx) error {
			if do(tx) == nil {
				t.Errorf("%s: it was kept with no reason", name)
			}
			return nil
		})
		same(t, name, sets(t, s), before)
	}
}

// TestRunnersInVainSaySinceWhen, for as long as each comes before those before it say nothing more.
// Two that end at once are written in any order, and a clock that is set back begins anew.
func TestRunnersInVainSaySinceWhen(t *testing.T) {
	inBubble(t, func(t bubble) {
		s, first := serving(t.T), now()
		const m, h = time.Minute, time.Hour
		for _, step := range []struct {
			after, ahead, holds time.Duration // ahead is how far the clock of that moment is
			since, until        time.Duration // from the first
		}{{0, 0, h, 0, h}, {0, 0, m, 0, h}, {h, 0, h, 0, 2 * h}, {h + m, 0, h, 2*h + m, 3*h + m},
			{0, 24 * h, h, 26*h + m, 27*h + m}, {0, 0, h, 2*h + m, 3*h + m}} {
			t.pass(step.after)
			update(t.T, s, func(tx *Tx) error {
				tx.now = tx.now.Add(step.ahead)
				return tx.SetRunnerError(1, "GitHub answers 500", step.holds)
			})
			if have := sets(t.T, s)[0]; !have.RunnerErrorSince.Equal(first.Add(step.since)) || !have.RunnerErrorUntil.Equal(first.Add(step.until)) {
				t.Errorf("they take no job since %s, until %s; want %s and %s after %s", have.RunnerErrorSince, have.RunnerErrorUntil, step.since, step.until, first)
			}
		}
	})
}

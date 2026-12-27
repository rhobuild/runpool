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
		const none SetState = "not there"
		wantedStill := []SetState{SetWanted, SetServing, SetRefused}
		known := append([]SetState{SetLeaving}, wantedStill...)
		stores := map[SetState]*Store{}
		for state, steps := range map[SetState]func(*Tx) error{
			none:       inOrder(adds(wanted), retires, deletes),
			SetWanted:  adds(wanted),
			SetServing: inOrder(adds(wanted), made(7)),
			SetRefused: inOrder(adds(wanted), refusesSet("scale_set_refused", "another has its labels")),
			SetLeaving: inOrder(adds(wanted), made(7), retires),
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
			states []SetState
		}{
			"made":           {made(8), wantedStill},
			"refused":        {refusesSet("scale_set_refused", ""), wantedStill},
			"made otherwise": {madeOtherwise(8, "scale_set_refused", ""), wantedStill},
			"troubled":       {troubles("credential_refused", ""), []SetState{SetWanted, SetServing, SetLeaving}},
			"mended":         {mends, []SetState{SetWanted, SetServing, SetLeaving}},
			"retired":        {retires, wantedStill},
			"deleted":        {deletes, []SetState{SetLeaving}},
			"heard":          {func(tx *Tx) error { return tx.SetHeard(1) }, known},
			"counted":        {func(tx *Tx) error { return tx.SetCounted(1, 2) }, known},
			"asked":          {func(tx *Tx) error { return tx.WordsAsked(1, []string{"gpu"}) }, known},
			"failed":         {func(tx *Tx) error { _, err := tx.StartFailed(1, time.Hour); return err }, known},
			"worked":         {func(tx *Tx) error { return tx.StartWorked(1) }, known},
		} {
			for state, s := range stores {
				before, want := sets(t.T, s), error(nil)
				if state == none {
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

// TestARefusedSetServesAgain once nothing refuses it, and tells its reason no
// more.
func TestARefusedSetServesAgain(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(adds(wanted), made(7), refusesSet("scale_set_refused", "another has its labels")))
	have := sets(t, s)[0]
	if have.State != SetRefused || have.Code != "scale_set_refused" || have.Text != "another has its labels" || have.Number != 7 {
		t.Fatalf("it is %+v; want one that is refused, and why", have)
	}
	same(t, "one that is still wanted", asks(t, s, wanted), have)
	update(t, s, made(9))
	have.State, have.Number, have.Trouble = SetServing, 9, Trouble{}
	same(t, "once GitHub has it", sets(t, s)[0], have)
}

// TestATroubleMovesNoSet: one that serves goes on serving what it can.
func TestATroubleMovesNoSet(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, adds(wanted))
	for _, state := range []SetState{SetWanted, SetServing, SetLeaving} {
		switch state {
		case SetServing:
			update(t, s, made(7))
		case SetLeaving:
			update(t, s, retires)
		case SetWanted, SetRefused:
		}
		before := sets(t, s)[0]
		update(t, s, troubles("credential_refused", "GitHub answers 401"))
		if have := sets(t, s)[0]; have.State != state || have.Code != "credential_refused" {
			t.Errorf("one that is %s is then %s, with %+v", state, have.State, have.Trouble)
		}
		update(t, s, mends)
		same(t, fmt.Sprintf("one that is %s, once it is mended", state), sets(t, s)[0], before)
	}
}

// TestATroubleOfASetKeepsItsBeginning while it is told again, also when what it
// says changes, or when it comes to refuse the set.
func TestATroubleOfASetKeepsItsBeginning(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, inOrder(adds(wanted), made(7)))
		began := now()
		tells := func(do func(*Tx) error, want Trouble) {
			t.Helper()
			update(t.T, s, do)
			same(t.T, "what is told", sets(t.T, s)[0].Trouble, want)
			t.pass(time.Minute)
		}
		tells(troubles("unreachable", "no answer"), Trouble{"unreachable", "no answer", began})
		tells(troubles("unreachable", "it answers 502"), Trouble{"unreachable", "it answers 502", began})
		tells(made(8), Trouble{"unreachable", "it answers 502", began}) // GitHub had lost it
		tells(refusesSet("unreachable", "for an hour"), Trouble{"unreachable", "for an hour", began})
		second := now()
		tells(refusesSet("scale_set_refused", ""), Trouble{Code: "scale_set_refused", Since: second})
		tells(madeOtherwise(9, "scale_set_refused", "one label"), Trouble{"scale_set_refused", "one label", second})
		if have := sets(t.T, s)[0]; have.State != SetRefused || have.Number != 9 {
			t.Errorf("one that was made otherwise is %+v", have)
		}
		if err := s.Update(t.Context(), madeOtherwise(0, "scale_set_refused", "")); err == nil {
			t.Error("a set with no number was made")
		}
		tells(retires, Trouble{})
		tells(troubles("scale_set_refused", ""), Trouble{Code: "scale_set_refused", Since: now()})
	})
}

// TestASetWithNoNumberDoesNotServe: an answer that gives none does not say that
// GitHub has the set, and the name finds it again.
func TestASetWithNoNumberDoesNotServe(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, adds(wanted))
	before := sets(t, s)
	update(t, s, func(tx *Tx) error {
		if made(0)(tx) == nil {
			t.Error("it serves with no number")
		}
		return nil
	})
	same(t, "the sets", sets(t, s), before)
}

// TestASetIsNotRefusedOrTroubledWithNoCode, or nothing would say why.
func TestASetIsNotRefusedOrTroubledWithNoCode(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(adds(wanted), made(7)))
	before := sets(t, s)
	for name, do := range map[string]func(*Tx) error{"refused": refusesSet("", "a text"), "troubled": troubles("", "a text")} {
		update(t, s, func(tx *Tx) error {
			if do(tx) == nil {
				t.Errorf("%s: it was kept with no code", name)
			}
			return nil
		})
		same(t, name, sets(t, s), before)
	}
}

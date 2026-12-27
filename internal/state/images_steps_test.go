// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	sqlite3 "modernc.org/sqlite/lib"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// TestAStepOutOfItsPlaceChangesNothing: its change may go on, so what it wrote
// before it was refused would stay.
func TestAStepOutOfItsPlaceChangesNothing(t *testing.T) {
	inBubble(t, func(t bubble) {
		const none ImageState = "not there"
		waiting := []ImageState{ImageCandidate, ImageCurrent, ImagePrevious}
		known := append([]ImageState{ImageFailed, ImageRetiring}, waiting...)
		stores := map[ImageState]*Store{}
		for state, steps := range map[ImageState]func(*Tx) error{
			none:           serves("0"),
			ImageCandidate: inOrder(serves("0"), proposes("1"), passes("1")),
			ImageCurrent:   inOrder(serves("0"), serves("1")),
			ImagePrevious:  inOrder(serves("1"), serves("2")),
			ImageFailed:    inOrder(serves("0"), proposes("1"), failsImage("1", "image_refused")),
			ImageRetiring:  inOrder(serves("0"), proposes("1"), proposes("2")),
		} {
			stores[state] = enter(t.T, Open, t.TempDir())
			update(t.T, stores[state], steps)
			if have := all(t.T, stores[state])[java+"@1"].State; have != state && state != none {
				t.Fatalf("the image is %s; want %s", have, state)
			}
		}
		t.pass(time.Minute) // a step that writes is seen by its moment
		undone := errors.New("the step was good")
		for name, step := range map[string]struct {
			do     func(*Tx) error
			states []ImageState
		}{
			"passed":        {passes("1"), known},
			"failed":        {failsImage("1", "image_refused"), []ImageState{ImageCandidate, ImageFailed}},
			"current":       {makesCurrent("1"), []ImageState{ImageCandidate, ImagePrevious}}, // the failed one has no check that passed
			"back":          {goesBack("1"), []ImageState{ImageCurrent}},
			"start failed":  {func(tx *Tx) error { _, err := tx.RecordImageStartFailure(java, "1"); return err }, known},
			"started":       {func(tx *Tx) error { return tx.RecordImageStart(java, "1") }, known},
			"job finished":  {finishesJob("1"), known},
			"end of life":   {func(tx *Tx) error { return tx.RecordRunnerEOL(java, "1", now(), EOLFromGitHub) }, known},
			"error":         {func(tx *Tx) error { return tx.SetImageError(java, "1", "image_missing", "") }, waiting},
			"error cleared": {func(tx *Tx) error { return tx.ClearImageError(java, "1") }, waiting},
			"forgotten":     {forgets("1"), []ImageState{ImageRetiring}},
		} {
			for state, s := range stores {
				before, want := all(t.T, s), error(nil)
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
				same(t.T, fmt.Sprintf("%s, of one that is %s", name, state), all(t.T, s), before)
			}
		}
	})
}

// TestAFailureOrAnErrorSaysWhy, or nothing of it is kept.
func TestAFailureOrAnErrorSaysWhy(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(serves("1"), serves("2"), proposes("3")))
	before := all(t, s)
	for name, do := range map[string]func(*Tx) error{
		"failed": func(tx *Tx) error { return tx.FailImage(java, "3", "", "a text") },
		"back":   func(tx *Tx) error { return tx.ReturnToPreviousImage(java, "2", "", "a text") },
		"error":  func(tx *Tx) error { return tx.SetImageError(java, "2", "", "a text") },
	} {
		update(t, s, func(tx *Tx) error {
			if do(tx) == nil {
				t.Errorf("%s: it was kept with no code", name)
			}
			return nil
		})
		same(t, name, all(t, s), before)
	}
}

func TestWithNoWayBackTheImageStays(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, serves("1"))
	update(t, s, func(tx *Tx) error { wants(t, goesBack("1")(tx), ErrNotFound); return nil })
	stand(t, s, "then", map[string]ImageState{"1": ImageCurrent})
}

// TestANameHasOneImageInEachState, whoever writes it, and any number that are
// retiring.
func TestANameHasOneImageInEachState(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	for _, state := range []ImageState{ImageCandidate, ImageCurrent, ImagePrevious, ImageFailed, ImageRetiring} {
		err := s.Update(t.Context(), func(tx *Tx) error {
			for _, digest := range []string{"1", "2"} {
				if err := tx.setImageState(sqlitedb.RunnerImage{Reference: java, Digest: digest}, state); err != nil {
					return err
				}
			}
			return nil
		})
		if state == ImageRetiring && err != nil || state != ImageRetiring && code(err) != sqlite3.SQLITE_CONSTRAINT_UNIQUE {
			t.Errorf("a second image that is %s gives %v", state, err)
		}
	}
}

// TestAnImageThatRetiresIsStillKnown: nothing else says that Runpool pulled it.
func TestAnImageThatRetiresIsStillKnown(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, inOrder(serves("1"), func(tx *Tx) error { return tx.SetImageError(java, "1", "image_missing", "") }))
		update(t.T, s, serves("2"))
		t.pass(time.Minute)
		update(t.T, s, finishesJob("2"))
		i := all(t.T, s)[java+"@1"]
		if i.State != ImageRetiring || i.StateAt != now() || i.ErrorInfo != (ErrorInfo{}) {
			t.Errorf("it is %s since %s, with %+v", i.State, i.StateAt, i.ErrorInfo)
		}
		update(t.T, s, forgets("1"))
		stand(t.T, s, "once it is out of the engine", map[string]ImageState{"2": ImageCurrent})
	})
}

func TestAnImageThatNobodyNamesGoes(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	retires := func(tx *Tx) error { return tx.RetireImages(java) }
	update(t, s, func(tx *Tx) error { return tx.ProposeImage(github, "1", "", time.Time{}) })
	update(t, s, inOrder(serves("1"), serves("2"), proposes("3"), failsImage("3", "image_refused"), retires))
	stand(t, s, "all of its states but one", map[string]ImageState{"1": ImageRetiring, "2": ImageRetiring, "3": ImageRetiring})
	update(t, s, inOrder(proposes("4"), retires))
	stand(t, s, "and the last one",
		map[string]ImageState{"1": ImageRetiring, "2": ImageRetiring, "3": ImageRetiring, "4": ImageRetiring})
	if state := all(t, s)[github+"@1"].State; state != ImageCandidate {
		t.Errorf("the image of another name is %s", state)
	}
	update(t, s, retires) // there is none by now
}

// TestATagThatMovesEachDayKeepsFewRows: each kind of day comes after each other,
// and what retires is out of the engine by the next one.
func TestATagThatMovesEachDayKeepsFewRows(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, serves("first"))
		kinds := []func(string) func(*Tx) error{
			proposes,
			func(d string) func(*Tx) error { return inOrder(proposes(d), failsImage(d, "image_refused")) },
			serves,
			func(d string) func(*Tx) error { return inOrder(serves(d), finishesJob(d)) },
			func(d string) func(*Tx) error { return inOrder(serves(d), goesBack(d)) },
		}
		day, most := 0, 0
		for _, one := range kinds {
			for _, other := range kinds {
				for _, kind := range []func(string) func(*Tx) error{one, other} {
					t.pass(24 * time.Hour)
					day++
					update(t.T, s, kind(fmt.Sprint(day)))
					staying := 0
					for _, i := range all(t.T, s) {
						if i.State == ImageRetiring {
							update(t.T, s, forgets(i.Digest))
						} else {
							staying++
						}
					}
					most = max(most, staying)
				}
			}
		}
		if have := len(all(t.T, s)); most != 3 || have > most {
			t.Errorf("after %d days it has %d images, and had %d at most; want 3 at most", day, have, most)
		}
	})
}

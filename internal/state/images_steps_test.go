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
		waiting := []ImageState{ImageCandidate, ImageInForce, ImagePrevious}
		known := append([]ImageState{ImageRefused, ImageLeaving}, waiting...)
		stores := map[ImageState]*Store{}
		for state, steps := range map[ImageState]func(*Tx) error{
			none:           serves("0"),
			ImageCandidate: inOrder(serves("0"), proposes("1"), proves("1")),
			ImageInForce:   inOrder(serves("0"), serves("1")),
			ImagePrevious:  inOrder(serves("1"), serves("2")),
			ImageRefused:   inOrder(serves("0"), proposes("1"), refuses("1", "image_refused")),
			ImageLeaving:   inOrder(serves("0"), proposes("1"), proposes("2")),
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
			"proved":    {proves("1"), known},
			"refused":   {refuses("1", "image_refused"), []ImageState{ImageCandidate, ImageRefused}},
			"in force":  {putsInForce("1"), []ImageState{ImageCandidate, ImagePrevious}}, // the refused one has no proof
			"back":      {goesBack("1"), []ImageState{ImageInForce}},
			"failed":    {func(tx *Tx) error { _, err := tx.ImageFailed(java, "1"); return err }, known},
			"worked":    {func(tx *Tx) error { return tx.ImageWorked(java, "1") }, known},
			"finished":  {finishes("1"), known},
			"ends":      {func(tx *Tx) error { return tx.ImageEnds(java, "1", now(), EndByGitHub) }, known},
			"troubled":  {func(tx *Tx) error { return tx.ImageTrouble(java, "1", "image_missing", "") }, waiting},
			"mended":    {func(tx *Tx) error { return tx.ImageMended(java, "1") }, waiting},
			"forgotten": {forgets("1"), []ImageState{ImageLeaving}},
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

// TestARefusalOrATroubleSaysWhy, or nothing of it is kept.
func TestARefusalOrATroubleSaysWhy(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(serves("1"), serves("2"), proposes("3")))
	before := all(t, s)
	for name, do := range map[string]func(*Tx) error{
		"refused":  func(tx *Tx) error { return tx.ImageRefused(java, "3", "", "a text") },
		"back":     func(tx *Tx) error { return tx.BackToPrevious(java, "2", "", "a text") },
		"troubled": func(tx *Tx) error { return tx.ImageTrouble(java, "2", "", "a text") },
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
	stand(t, s, "then", map[string]ImageState{"1": ImageInForce})
}

// TestANameHasOneImageInEachState, whoever writes it, and any number that leave.
func TestANameHasOneImageInEachState(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	for _, state := range []ImageState{ImageCandidate, ImageInForce, ImagePrevious, ImageRefused, ImageLeaving} {
		err := s.Update(t.Context(), func(tx *Tx) error {
			for _, digest := range []string{"1", "2"} {
				if err := tx.placeImage(sqlitedb.RunnerImage{Reference: java, Digest: digest}, state); err != nil {
					return err
				}
			}
			return nil
		})
		if state == ImageLeaving && err != nil || state != ImageLeaving && code(err) != sqlite3.SQLITE_CONSTRAINT_UNIQUE {
			t.Errorf("a second image that is %s gives %v", state, err)
		}
	}
}

// TestAnImageThatLeavesIsStillKnown: nothing else says that Runpool pulled it.
func TestAnImageThatLeavesIsStillKnown(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, inOrder(serves("1"), func(tx *Tx) error { return tx.ImageTrouble(java, "1", "image_missing", "") }))
		update(t.T, s, serves("2"))
		t.pass(time.Minute)
		update(t.T, s, finishes("2"))
		i := all(t.T, s)[java+"@1"]
		if i.State != ImageLeaving || i.StateAt != now() || i.Trouble != (Trouble{}) {
			t.Errorf("it is %s since %s, with %+v", i.State, i.StateAt, i.Trouble)
		}
		update(t.T, s, forgets("1"))
		stand(t.T, s, "once it is out of the engine", map[string]ImageState{"2": ImageInForce})
	})
}

func TestAnImageThatNobodyNamesGoes(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	retires := func(tx *Tx) error { return tx.RetireImages(java) }
	update(t, s, func(tx *Tx) error { return tx.ProposeImage(github, "1", "", time.Time{}) })
	update(t, s, inOrder(serves("1"), serves("2"), proposes("3"), refuses("3", "image_refused"), retires))
	stand(t, s, "all of its states but one", map[string]ImageState{"1": ImageLeaving, "2": ImageLeaving, "3": ImageLeaving})
	update(t, s, inOrder(proposes("4"), retires))
	stand(t, s, "and the last one",
		map[string]ImageState{"1": ImageLeaving, "2": ImageLeaving, "3": ImageLeaving, "4": ImageLeaving})
	if state := all(t, s)[github+"@1"].State; state != ImageCandidate {
		t.Errorf("the image of another name is %s", state)
	}
	update(t, s, retires) // there is none by now
}

// TestATagThatMovesEachDayKeepsFewRows: each kind of day comes after each other,
// and what leaves is out of the engine by the next one.
func TestATagThatMovesEachDayKeepsFewRows(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, serves("first"))
		kinds := []func(string) func(*Tx) error{
			proposes,
			func(d string) func(*Tx) error { return inOrder(proposes(d), refuses(d, "image_refused")) },
			serves,
			func(d string) func(*Tx) error { return inOrder(serves(d), finishes(d)) },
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
						if i.State == ImageLeaving {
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

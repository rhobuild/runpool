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
			"error":         {func(tx *Tx) error { return tx.SetImageError(java, "1", "image_missing", "") }, waiting},
			"error cleared": {func(tx *Tx) error { return tx.ClearImageError(java, "1") }, waiting},
			"claimed":       {func(tx *Tx) error { return tx.ClaimImage(java, "1") }, known},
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

// TestAnImageHasANameAndADigest, and a date that is of a version.
func TestAnImageHasANameAndADigest(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, proposes("1"))
	before := all(t, s)
	for _, n := range []NewImage{{Reference: java}, {Digest: "2"}, {Reference: java, Digest: "2", RunnerPublishedAt: now()}} {
		update(t, s, func(tx *Tx) error { // the change goes on
			if tx.ProposeImage(n) == nil {
				t.Errorf("%+v is kept", n)
			}
			return nil
		})
	}
	same(t, "the images", all(t, s), before)
}

// TestADigestHasOneRunner: a check that names none, or another one, is not of the image that
// was asked for, and its change goes on.
func TestADigestHasOneRunner(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	of := func(version string) NewImage { return NewImage{Reference: java, Digest: "1", RunnerVersion: version} }
	for name, one := range map[string]struct {
		known, said string
		good        bool
	}{
		"the first that is told": {"", "2.339.1", true},
		"the same":               {"2.339.1", "2.339.1", true},
		"another":                {"2.339.1", "2.340.0", false},
		"none":                   {"2.339.1", "", false},
		"none, and none before":  {"", "", false},
	} {
		update(t, s, func(tx *Tx) error { return errors.Join(tx.RetireImages(java), tx.ProposeImage(of(one.known))) })
		update(t, s, func(tx *Tx) error {
			if err := tx.RecordImageCheckPassed(java, "1", one.said); one.good != (err == nil) || code(err) != 0 {
				t.Errorf("%s: %v", name, err)
			}
			return nil
		})
		want := one.known
		if one.good {
			want = one.said
		}
		if i := all(t, s)[java+"@1"]; i.RunnerVersion != want || i.CheckPassedAt.IsZero() == one.good {
			t.Errorf("%s: then it has the runner %q, and passed its check at %s", name, i.RunnerVersion, i.CheckPassedAt)
		}
	}
}

// TestAnEndOfLifeIsOfEachImageOfTheVersion, by whatever name, and of no other.
func TestAnEndOfLifeIsOfEachImageOfTheVersion(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, inOrder(serves("1"), func(tx *Tx) error {
			return errors.Join(tx.ProposeImage(NewImage{Reference: github, Digest: "1", RunnerVersion: "2.339.1"}),
				tx.ProposeImage(NewImage{Reference: github + "-next", Digest: "2", RunnerVersion: "2.340.0"}))
		}, proposes("3")))
		eol := now().Add(aMonth)
		update(t.T, s, func(tx *Tx) error {
			wants(t.T, tx.RecordRunnerEOL("2.338.0", eol, EOLFromGitHub), ErrNotFound)
			if err := tx.RecordRunnerEOL("", eol, EOLFromGitHub); err == nil || code(err) != 0 {
				t.Errorf("of no version: %v", err)
			}
			return tx.RecordRunnerEOL("2.339.1", eol, EOLFromGitHub)
		})
		for which, i := range all(t.T, s) {
			if has := i.RunnerEOLAt == eol && i.RunnerEOLSource == EOLFromGitHub; has != (i.RunnerVersion == "2.339.1") || !has && i.RunnerEOLSource != "" {
				t.Errorf("%s with the runner %q ends at %s, by %q", which, i.RunnerVersion, i.RunnerEOLAt, i.RunnerEOLSource)
			}
		}
	})
}

// TestAnImageStaysWhileARunnerIsInIt: whoever forgot it sooner would have it removed from
// under the runner, or left in the engine for ever.
func TestAnImageStaysWhileARunnerIsInIt(t *testing.T) {
	s := serving(t)
	update(t, s, inOrder(serves("2"), starts(forJob("in the first")), func(tx *Tx) error { return tx.RetireImages(java) }))
	for _, step := range []func(*Tx) error{provisions(1), registers(1), finishes(1, End{}), removes(1)} {
		update(t, s, func(tx *Tx) error { // the change goes on
			wants(t, forgets("1")(tx), ErrWrongState)
			return nil
		})
		update(t, s, step)
	}
	stand(t, s, "the images", map[string]ImageState{"1": ImageRetiring, "2": ImageRetiring})
	update(t, s, inOrder(func(tx *Tx) error { return tx.ProposeImage(NewImage{Reference: github, Digest: "2"}) }, func(tx *Tx) error {
		n := forProbe("in the second by another name")
		n.ImageReference, n.ImageDigest = github, "2"
		return starts(n)(tx)
	}))
	update(t, s, inOrder(forgets("1"), forgets("2")))
	stand(t, s, "once nobody is in them", map[string]ImageState{})
}

// TestAnotherEngineHasPassedNoImage: a state that is moved to another machine tells of images
// that this one has under the same names, or never had. The same engine in another version has
// them all.
func TestAnotherEngineHasPassedNoImage(t *testing.T) {
	another, other := engine, engine
	another.ID, other.Architecture = "two", "amd64"
	for name, next := range map[string]Engine{"another engine": another, "another architecture": other} {
		s := enter(t, Open, t.TempDir())
		update(t, s, func(tx *Tx) error { return tx.RecordEngine(engine) })
		update(t, s, inOrder(serves("1"), serves("2"), proposes("3"), passes("3")))
		before, newer := all(t, s), engine
		newer.Version = "30.0.0"
		update(t, s, func(tx *Tx) error { return tx.RecordEngine(newer) })
		same(t, "with a newer version", all(t, s), before)
		update(t, s, func(tx *Tx) error { return tx.RecordEngine(next) })
		for _, i := range all(t, s) {
			if i.State != ImageRetiring || !i.CheckPassedAt.IsZero() || !i.Preexisting {
				t.Errorf("%s: then the image is %+v", name, i)
			}
		}
		update(t, s, proposes("2"))
		stand(t, s, name, map[string]ImageState{"1": ImageRetiring, "2": ImageCandidate, "3": ImageRetiring})
	}
}

// TestAnImageThatIsGoneIsClaimed: it was somebody's, and what comes in its place is Runpool's.
// It stays so for as long as its row is there, whatever is told of it later.
func TestAnImageThatIsGoneIsClaimed(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	somebodys := NewImage{Reference: java, Digest: "1", Preexisting: true}
	update(t, s, func(tx *Tx) error { return tx.ProposeImage(somebodys) })
	if !all(t, s)[java+"@1"].Preexisting {
		t.Fatal("one that the machine had is taken for one of Runpool")
	}
	update(t, s, func(tx *Tx) error { return tx.ClaimImage(java, "1") })
	update(t, s, func(tx *Tx) error { return tx.ProposeImage(somebodys) })
	if all(t, s)[java+"@1"].Preexisting {
		t.Error("it is still somebody's")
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
				row := sqlitedb.RunnerImage{Reference: java, Digest: digest, LastCheckedAt: 1, CheckPassedAt: 1}
				if state == ImageFailed {
					row.ErrorCode, row.ErrorSince = "image_refused", 1
				}
				if err := tx.setImageState(row, state); err != nil {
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

// TestAnImageThatRetiresIsStillKnown: nothing else says that the machine has it.
func TestAnImageThatRetiresIsStillKnown(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, inOrder(serves("1"), func(tx *Tx) error { return tx.SetImageError(java, "1", "image_missing", "") }))
		update(t.T, s, serves("2"))
		t.pass(time.Minute)
		update(t.T, s, finishesJob("2"))
		i := all(t.T, s)[java+"@1"]
		if i.State != ImageRetiring || i.StateChangedAt != now() || i.ErrorInfo != (ErrorInfo{}) {
			t.Errorf("it is %s since %s, with %+v", i.State, i.StateChangedAt, i.ErrorInfo)
		}
		update(t.T, s, forgets("1"))
		stand(t.T, s, "once it is out of the engine", map[string]ImageState{"2": ImageCurrent})
	})
}

// TestWhatTheMachineHadIsNeverRunpools, or an image of the operator would leave with
// its row. What Runpool pulled is its own by the name that it pulled it by, and not by another.
func TestWhatTheMachineHadIsNeverRunpools(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	asks := func(reference, digest string, there bool) func(*Tx) error {
		return func(tx *Tx) error {
			return tx.ProposeImage(NewImage{Reference: reference, Digest: digest, Preexisting: there})
		}
	}
	for _, step := range []struct {
		name string
		do   func(*Tx) error
		of   string
		want bool
	}{
		{"one that it had", asks(java, "1", true), java + "@1", true},
		{"the same, asked for again", asks(java, "1", false), java + "@1", true},
		{"one that it had not", asks(java, "2", false), java + "@2", false},
		{"the same, which is there by now", asks(java, "2", true), java + "@2", false},
		{"the first, once it comes back", asks(java, "1", false), java + "@1", true},
		{"the second, once it comes back", asks(java, "2", true), java + "@2", false},
		{"the first by another name", asks(github, "1", true), github + "@1", true},
		{"the second by another name", asks(github, "2", true), github + "@2", true},
	} {
		update(t, s, step.do)
		i, there := all(t, s)[step.of]
		if !there || i.State != ImageCandidate || i.Preexisting != step.want {
			t.Errorf("%s: it was there before is %t, and it is %q; want %t", step.name, i.Preexisting, i.State, step.want)
		}
	}
	update(t, s, inOrder(proposes("1"), passes("1"), makesCurrent("1")))
	if !all(t, s)[java+"@1"].Preexisting {
		t.Error("once it is current nobody knows that the machine had it")
	}
}

func TestAnImageThatNobodyNamesGoes(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	retires := func(tx *Tx) error { return tx.RetireImages(java) }
	update(t, s, func(tx *Tx) error { return tx.ProposeImage(NewImage{Reference: github, Digest: "1"}) })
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

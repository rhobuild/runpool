// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

const java, github = "ghcr.io/example/ci-java:21", "ghcr.io/actions/actions-runner"

// all gives the images of a store, each of them by its name and digest, which is
// how the store gives them in order.
func all(t *testing.T, s *Store) map[string]Image {
	t.Helper()
	images := map[string]Image{}
	if err := s.View(t.Context(), func(v *View) error {
		list, err := v.Images()
		for _, i := range list {
			images[i.Reference+"@"+i.Digest] = i
		}
		if len(images) != len(list) || !slices.IsSortedFunc(list, func(a, b Image) int {
			return cmp.Or(strings.Compare(a.Reference, b.Reference), strings.Compare(a.Digest, b.Digest))
		}) {
			t.Errorf("the images are not in order, or one is there twice: %+v", list)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return images
}

// stand wants the images of one name, by their digests, to have these states and
// no others.
func stand(t *testing.T, s *Store, when string, want map[string]ImageState) {
	t.Helper()
	have := map[string]ImageState{}
	for _, i := range all(t, s) {
		if i.Reference == java {
			have[i.Digest] = i.State
		}
	}
	if !maps.Equal(have, want) {
		t.Errorf("%s: the images are %v; want %v", when, have, want)
	}
}

// The steps of an image of java, each for one digest.
func proposes(digest string) func(*Tx) error {
	return func(tx *Tx) error { return tx.ProposeImage(NewImage{Reference: java, Digest: digest}) }
}

func passes(digest string) func(*Tx) error {
	return func(tx *Tx) error { return tx.RecordImageCheckPassed(java, digest, "2.339.1") }
}

func failsImage(digest, code string) func(*Tx) error {
	return func(tx *Tx) error { return tx.FailImage(java, digest, code, "it has no Docker") }
}

func makesCurrent(digest string) func(*Tx) error {
	return func(tx *Tx) error { return tx.MakeImageCurrent(java, digest) }
}

func finishesJob(digest string) func(*Tx) error {
	return func(tx *Tx) error { return tx.RecordImageJobFinished(java, digest) }
}

func goesBack(digest string) func(*Tx) error {
	return func(tx *Tx) error { return tx.ReturnToPreviousImage(java, digest, "start_failing", "3 starts failed") }
}

func forgets(digest string) func(*Tx) error {
	return func(tx *Tx) error { return tx.ForgetImage(java, digest) }
}

// serves brings a digest from nothing to be the current one.
func serves(digest string) func(*Tx) error {
	return inOrder(proposes(digest), passes(digest), makesCurrent(digest))
}

// inOrder makes one change of several steps, and stops at the first that fails.
func inOrder(steps ...func(*Tx) error) func(*Tx) error {
	return func(tx *Tx) error {
		for _, step := range steps {
			if err := step(tx); err != nil {
				return err
			}
		}
		return nil
	}
}

func TestWhatIsKnownOfAnImageIsGivenBack(t *testing.T) {
	inBubble(t, func(t bubble) {
		dir := t.TempDir()
		s := enter(t.T, Open, dir)
		same(t.T, "a new store", all(t.T, s), map[string]Image{})
		began := now()
		published, eol := began.Add(-10*24*time.Hour), began.Add(30*24*time.Hour)
		update(t.T, s, func(tx *Tx) error {
			return tx.ProposeImage(NewImage{Reference: github, Digest: "sha256:1", RunnerVersion: "2.339.1", RunnerPublishedAt: published, Preexisting: true})
		})
		update(t.T, s, proposes("sha256:1")) // the same digest by another name is another image
		t.pass(time.Minute)
		checked := now()
		update(t.T, s, func(tx *Tx) error { return tx.RecordImageCheckPassed(github, "sha256:1", "2.339.1") })
		t.pass(time.Minute)
		serving := now()
		update(t.T, s, func(tx *Tx) error { return tx.MakeImageCurrent(github, "sha256:1") })
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error {
			if n, err := tx.RecordImageStartFailure(github, "sha256:1"); n != 1 || err != nil {
				t.Errorf("the first start that failed is number %d, %v", n, err)
			}
			return tx.RecordRunnerEOL("2.339.1", eol, EOLFromRunpool)
		})
		closed(t.T, s)
		same(t.T, "the images", all(t.T, enter(t.T, OpenReadOnly, dir)), map[string]Image{
			github + "@sha256:1": {
				Reference: github, Digest: "sha256:1", RunnerVersion: "2.339.1", RunnerPublishedAt: published,
				State: ImageCurrent, StateChangedAt: serving, LastCheckedAt: checked, CheckPassedAt: checked,
				ConsecutiveStartFailures: 1, RunnerEOLAt: eol, RunnerEOLSource: EOLFromRunpool, Preexisting: true,
			},
			java + "@sha256:1": {Reference: java, Digest: "sha256:1", State: ImageCandidate, StateChangedAt: began},
		})
	})
}

// TestAnImageWithNoNewerVersionHasNoEndOfLife: GitHub said it, which is something
// else than nobody having asked.
func TestAnImageWithNoNewerVersionHasNoEndOfLife(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, inOrder(proposes("1"), passes("1"),
			func(tx *Tx) error { return tx.RecordRunnerEOL("2.339.1", now().Add(time.Hour), EOLFromRunpool) },
			func(tx *Tx) error { return tx.RecordRunnerEOL("2.339.1", time.Time{}, EOLFromGitHub) }))
		said := all(t.T, s)[java+"@1"]
		if !said.RunnerEOLAt.IsZero() || said.RunnerEOLSource != EOLFromGitHub {
			t.Errorf("its runner has its end of life at %s, by %q", said.RunnerEOLAt, said.RunnerEOLSource)
		}
		for source, at := range map[EOLSource]time.Time{EOLFromRunpool: {}, "": now(), "another": now()} {
			update(t.T, s, func(tx *Tx) error { // the change goes on
				if err := tx.RecordRunnerEOL("2.339.1", at, source); err == nil || code(err) != 0 {
					t.Errorf("by %q, at %s: %v", source, at, err)
				}
				return nil
			})
		}
		same(t.T, "what GitHub said", all(t.T, s)[java+"@1"], said)
	})
}

// TestTheWordsOfAnImageAreOfTheForm: a store that a former version wrote is read
// by them.
func TestTheWordsOfAnImageAreOfTheForm(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, inOrder(proposes("1"), passes("1")))
	for source, want := range map[EOLSource]string{EOLFromGitHub: "candidate github", EOLFromRunpool: "candidate runpool"} {
		update(t, s, func(tx *Tx) error { return tx.RecordRunnerEOL("2.339.1", now(), source) })
		var got string
		if err := s.db.QueryRow("SELECT state || ' ' || runner_eol_source FROM runner_images").Scan(&got); err != nil {
			t.Fatal(err)
		}
		same(t, "the words", got, want)
	}
}

// TestOnlyWhatTheNameHasNowWaits, whichever state the digest had before.
func TestOnlyWhatTheNameHasNowWaits(t *testing.T) {
	inBubble(t, func(t bubble) {
		for _, test := range []struct {
			name   string
			before []func(*Tx) error
			digest string
			want   map[string]ImageState
		}{
			{"a new one", nil, "9", map[string]ImageState{"9": ImageCandidate}},
			{"one after a candidate", []func(*Tx) error{proposes("1")}, "9",
				map[string]ImageState{"1": ImageRetiring, "9": ImageCandidate}},
			{"one after a failed one", []func(*Tx) error{proposes("1"), failsImage("1", "image_refused")}, "9",
				map[string]ImageState{"1": ImageRetiring, "9": ImageCandidate}},
			{"one after both", []func(*Tx) error{serves("1"), serves("2"), proposes("3"), goesBack("2")}, "9",
				map[string]ImageState{"1": ImageCurrent, "2": ImageRetiring, "3": ImageRetiring, "9": ImageCandidate}},
			{"the candidate again", []func(*Tx) error{proposes("1")}, "1", map[string]ImageState{"1": ImageCandidate}},
			{"the failed one again", []func(*Tx) error{proposes("1"), failsImage("1", "image_refused")}, "1",
				map[string]ImageState{"1": ImageFailed}},
			{"the current one again, after another", []func(*Tx) error{serves("1"), proposes("2")}, "1",
				map[string]ImageState{"1": ImageCurrent, "2": ImageRetiring}},
			{"the previous one again, after another", []func(*Tx) error{serves("1"), serves("2"), proposes("3")}, "1",
				map[string]ImageState{"1": ImagePrevious, "2": ImageCurrent, "3": ImageRetiring}},
			{"one that was retiring", []func(*Tx) error{proposes("1"), proposes("2")}, "1",
				map[string]ImageState{"1": ImageCandidate, "2": ImageRetiring}},
		} {
			s := enter(t.T, Open, t.TempDir())
			update(t.T, s, inOrder(inOrder(test.before...), proposes(test.digest)))
			stand(t.T, s, test.name, test.want)
		}
	})
}

// TestAnImageThatComesBackBeginsAgain: what was known of it was of another turn,
// so it needs its check again.
func TestAnImageThatComesBackBeginsAgain(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, inOrder(serves("1"), finishesJob("1"), serves("2"), finishesJob("2")))
		stand(t.T, s, "before", map[string]ImageState{"1": ImageRetiring, "2": ImageCurrent})
		t.pass(time.Minute)
		update(t.T, s, proposes("1"))
		same(t.T, "the image", all(t.T, s)[java+"@1"],
			Image{Reference: java, Digest: "1", State: ImageCandidate, StateChangedAt: now()})
		// One that has its state already keeps all that is known of it.
		update(t.T, s, serves("3"))
		before := all(t.T, s)
		t.pass(time.Minute)
		update(t.T, s, inOrder(proposes("2"), proposes("3")))
		same(t.T, "the previous one and the current one", all(t.T, s), before)
	})
}

func TestAFailedImageSaysSinceWhenAndItsLastCheck(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		first := now()
		update(t.T, s, inOrder(serves("1"), proposes("2"), passes("2"), failsImage("2", "image_refused")))
		t.pass(24 * time.Hour)
		update(t.T, s, failsImage("2", "image_refused"))
		i := all(t.T, s)[java+"@2"]
		same(t.T, "why", i.ErrorInfo, ErrorInfo{"image_refused", "it has no Docker", first})
		same(t.T, "since when it is failed", i.StateChangedAt, first)
		same(t.T, "its last check", i.LastCheckedAt, now())
		if !i.CheckPassedAt.IsZero() {
			t.Errorf("it failed, and a check that passed stays from %s", i.CheckPassedAt)
		}

		t.pass(24 * time.Hour)
		update(t.T, s, inOrder(passes("2"), makesCurrent("2")))
		if i := all(t.T, s)[java+"@2"]; i.State != ImageCurrent || i.ErrorInfo != (ErrorInfo{}) {
			t.Errorf("then it passes, and is %s with %+v", i.State, i.ErrorInfo)
		}
	})
}

func TestAnErrorOfAnImageLeavesItsState(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		missing := func(text string) func(*Tx) error {
			return func(tx *Tx) error { return tx.SetImageError(java, "1", "image_missing", text) }
		}
		first := now()
		update(t.T, s, inOrder(serves("1"), missing("the registry answers 401")))
		t.pass(time.Minute)
		update(t.T, s, missing("the registry answers 503"))
		i := all(t.T, s)[java+"@1"]
		same(t.T, "what is wrong", i.ErrorInfo, ErrorInfo{"image_missing", "the registry answers 503", first})
		same(t.T, "its state", i.State, ImageCurrent)
		same(t.T, "since when it has it", i.StateChangedAt, first)
		update(t.T, s, func(tx *Tx) error { return tx.ClearImageError(java, "1") })
		same(t.T, "once it is cleared", all(t.T, s)[java+"@1"].ErrorInfo, ErrorInfo{})
	})
}

// besides makes two images of another name current, one after the other.
func besides(tx *Tx) error {
	for _, digest := range []string{"1", "2"} {
		if err := errors.Join(tx.ProposeImage(NewImage{Reference: github, Digest: digest}),
			tx.RecordImageCheckPassed(github, digest, "2.339.1"), tx.MakeImageCurrent(github, digest)); err != nil {
			return err
		}
	}
	return nil
}

// TestTheWayBackIsAnImageThatFinishedAJob: one that only passed its check may
// fail with every job, and then the way back from the next would lead to it.
// Those of another name keep their states, also with the same digests.
func TestTheWayBackIsAnImageThatFinishedAJob(t *testing.T) {
	for _, test := range []struct {
		name  string
		steps []func(*Tx) error
		want  map[string]ImageState
	}{
		{"the first has none", []func(*Tx) error{serves("1")}, map[string]ImageState{"1": ImageCurrent}},
		{"it is the one before", []func(*Tx) error{serves("1"), finishesJob("1"), serves("2")},
			map[string]ImageState{"1": ImagePrevious, "2": ImageCurrent}},
		{"it is the one before, with no job, for want of another", []func(*Tx) error{serves("1"), serves("2")},
			map[string]ImageState{"1": ImagePrevious, "2": ImageCurrent}},
		{"it is an older one, when the one before had no job",
			[]func(*Tx) error{serves("1"), finishesJob("1"), serves("2"), serves("3")},
			map[string]ImageState{"1": ImagePrevious, "2": ImageRetiring, "3": ImageCurrent}},
		{"it goes after a job of the current one", []func(*Tx) error{serves("1"), serves("2"), finishesJob("2")},
			map[string]ImageState{"1": ImageRetiring, "2": ImageCurrent}},
		{"it stays after a late job of its own", []func(*Tx) error{serves("1"), serves("2"), finishesJob("1")},
			map[string]ImageState{"1": ImagePrevious, "2": ImageCurrent}},
		{"it stays after a late job of another",
			[]func(*Tx) error{serves("1"), finishesJob("1"), serves("2"), serves("3"), finishesJob("2")},
			map[string]ImageState{"1": ImagePrevious, "2": ImageRetiring, "3": ImageCurrent}},
		{"a job of a former turn does not count for the next",
			[]func(*Tx) error{serves("1"), finishesJob("1"), serves("2"), goesBack("2"), finishesJob("2"), serves("2"), serves("3")},
			map[string]ImageState{"1": ImagePrevious, "2": ImageRetiring, "3": ImageCurrent}},
		{"it is there still when its name has it again, and the current one fails",
			[]func(*Tx) error{serves("1"), finishesJob("1"), serves("2"), proposes("1"), goesBack("2")},
			map[string]ImageState{"1": ImageCurrent, "2": ImageFailed}},
		{"it becomes current when its name has it again, with no other check",
			[]func(*Tx) error{serves("1"), finishesJob("1"), serves("2"), proposes("1"), makesCurrent("1")},
			map[string]ImageState{"1": ImageCurrent, "2": ImageRetiring}},
	} {
		s := enter(t, Open, t.TempDir())
		update(t, s, besides)
		update(t, s, inOrder(test.steps...))
		stand(t, s, test.name, test.want)
		previous, current := all(t, s)[github+"@1"].State, all(t, s)[github+"@2"].State
		if previous != ImagePrevious || current != ImageCurrent {
			t.Errorf("%s: the images of another name are %s and %s", test.name, previous, current)
		}
	}
}

func TestThePreviousImageComesBack(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		checked := now()
		update(t.T, s, inOrder(serves("1"), finishesJob("1"), serves("2")))
		fails := func(digest string, want int) {
			t.Helper()
			update(t.T, s, func(tx *Tx) error {
				n, err := tx.RecordImageStartFailure(java, digest)
				if n != want {
					t.Errorf("%d starts in %s failed in a row; want %d", n, digest, want)
				}
				return err
			})
		}
		fails("1", 1) // it began before the other was current
		fails("2", 1)
		fails("2", 2)
		update(t.T, s, func(tx *Tx) error { return tx.RecordImageStart(java, "2") })
		fails("2", 1)
		fails("2", 2)
		fails("2", 3)
		t.pass(time.Minute)
		update(t.T, s, goesBack("2"))
		images := all(t.T, s)
		same(t.T, "why the other failed", images[java+"@2"].ErrorInfo, ErrorInfo{"start_failing", "3 starts failed", now()})
		if i := images[java+"@2"]; i.State != ImageFailed || !i.CheckPassedAt.IsZero() || i.LastCheckedAt != checked {
			t.Errorf("the other is %s, and its check was at %s and passed at %s", i.State, i.LastCheckedAt, i.CheckPassedAt)
		}
		same(t.T, "the previous one", images[java+"@1"], Image{Reference: java, Digest: "1", RunnerVersion: "2.339.1",
			State: ImageCurrent, StateChangedAt: now(), LastCheckedAt: checked, CheckPassedAt: checked})

		update(t.T, s, inOrder(passes("2"), makesCurrent("2")))
		fails("2", 1) // those of its last turn are not counted
	})
}

// TestAFailedImageGivesWayToTheNext: a name tells one that failed, the last.
func TestAFailedImageGivesWayToTheNext(t *testing.T) {
	waits := inOrder(serves("1"), serves("2"), proposes("3"), passes("3"))
	for _, test := range []struct {
		name  string
		steps func(*Tx) error
		want  map[string]ImageState
	}{
		{"one waits while another fails", goesBack("2"),
			map[string]ImageState{"1": ImageCurrent, "2": ImageFailed, "3": ImageCandidate}},
		{"and fails too", inOrder(goesBack("2"), failsImage("3", "image_refused")),
			map[string]ImageState{"1": ImageCurrent, "2": ImageRetiring, "3": ImageFailed}},
		{"and becomes current", inOrder(goesBack("2"), makesCurrent("3")),
			map[string]ImageState{"1": ImagePrevious, "2": ImageRetiring, "3": ImageCurrent}},
		{"and the failed one passes before it", inOrder(goesBack("2"), passes("2"), makesCurrent("2")),
			map[string]ImageState{"1": ImagePrevious, "2": ImageCurrent, "3": ImageCandidate}},
		{"one failed, and then another does", inOrder(failsImage("3", "image_refused"), goesBack("2")),
			map[string]ImageState{"1": ImageCurrent, "2": ImageFailed, "3": ImageRetiring}},
	} {
		s := enter(t, Open, t.TempDir())
		update(t, s, inOrder(waits, test.steps))
		stand(t, s, test.name, test.want)
	}
}

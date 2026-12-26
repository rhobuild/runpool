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
	return func(tx *Tx) error { return tx.ProposeImage(java, digest, "", time.Time{}) }
}

func proves(digest string) func(*Tx) error {
	return func(tx *Tx) error { return tx.ImageProved(java, digest, "2.339.1") }
}

func refuses(digest, code string) func(*Tx) error {
	return func(tx *Tx) error { return tx.ImageRefused(java, digest, code, "it has no Docker") }
}

func putsInForce(digest string) func(*Tx) error {
	return func(tx *Tx) error { return tx.PutInForce(java, digest) }
}

func finishes(digest string) func(*Tx) error {
	return func(tx *Tx) error { return tx.ImageFinished(java, digest) }
}

func goesBack(digest string) func(*Tx) error {
	return func(tx *Tx) error { return tx.BackToPrevious(java, digest, "start_failing", "3 starts failed") }
}

func forgets(digest string) func(*Tx) error {
	return func(tx *Tx) error { return tx.ForgetImage(java, digest) }
}

// serves brings a digest from nothing to be the one in force.
func serves(digest string) func(*Tx) error {
	return inOrder(proposes(digest), proves(digest), putsInForce(digest))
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
		published, ends := began.Add(-10*24*time.Hour), began.Add(30*24*time.Hour)
		update(t.T, s, func(tx *Tx) error { return tx.ProposeImage(github, "sha256:1", "2.339.1", published) })
		update(t.T, s, proposes("sha256:1")) // the same digest by another name is another image
		t.pass(time.Minute)
		proved := now()
		update(t.T, s, func(tx *Tx) error { return tx.ImageProved(github, "sha256:1", "2.339.2") })
		t.pass(time.Minute)
		serving := now()
		update(t.T, s, func(tx *Tx) error { return tx.PutInForce(github, "sha256:1") })
		t.pass(time.Minute)
		update(t.T, s, func(tx *Tx) error {
			if n, err := tx.ImageFailed(github, "sha256:1"); n != 1 || err != nil {
				t.Errorf("the first start that failed is number %d, %v", n, err)
			}
			return tx.ImageEnds(github, "sha256:1", ends, EndCounted)
		})
		closed(t.T, s)
		same(t.T, "the images", all(t.T, enter(t.T, OpenReadOnly, dir)), map[string]Image{
			github + "@sha256:1": {
				Reference: github, Digest: "sha256:1", Version: "2.339.2", PublishedAt: published,
				State: ImageInForce, StateAt: serving,
				ProvedAt: proved, Failures: 1, EndsAt: ends, EndsSource: EndCounted,
			},
			java + "@sha256:1": {Reference: java, Digest: "sha256:1", State: ImageCandidate, StateAt: began},
		})
	})
}

// TestAnImageWithNoNewerVersionHasNoEnd: GitHub said it, which is something else
// than nobody having asked.
func TestAnImageWithNoNewerVersionHasNoEnd(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, inOrder(proposes("1"),
			func(tx *Tx) error { return tx.ImageEnds(java, "1", now().Add(time.Hour), EndCounted) },
			func(tx *Tx) error { return tx.ImageEnds(java, "1", time.Time{}, EndByGitHub) }))
		if i := all(t.T, s)[java+"@1"]; !i.EndsAt.IsZero() || i.EndsSource != EndByGitHub {
			t.Errorf("it ends at %s by %q", i.EndsAt, i.EndsSource)
		}
	})
}

// TestTheWordsOfAnImageAreOfTheForm: a store that a former version wrote is read
// by them.
func TestTheWordsOfAnImageAreOfTheForm(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	update(t, s, proposes("1"))
	for source, want := range map[EndSource]string{EndByGitHub: "candidate github", EndCounted: "candidate counted"} {
		update(t, s, func(tx *Tx) error { return tx.ImageEnds(java, "1", time.Time{}, source) })
		var got string
		if err := s.db.QueryRow("SELECT state || ' ' || ends_source FROM runner_images").Scan(&got); err != nil {
			t.Fatal(err)
		}
		same(t, "the words", got, want)
	}
}

// TestOnlyWhatTheNameHasNowWaits, whichever place the digest had before.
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
				map[string]ImageState{"1": ImageLeaving, "9": ImageCandidate}},
			{"one after a refused one", []func(*Tx) error{proposes("1"), refuses("1", "image_refused")}, "9",
				map[string]ImageState{"1": ImageLeaving, "9": ImageCandidate}},
			{"one after both", []func(*Tx) error{serves("1"), serves("2"), proposes("3"), goesBack("2")}, "9",
				map[string]ImageState{"1": ImageInForce, "2": ImageLeaving, "3": ImageLeaving, "9": ImageCandidate}},
			{"the candidate again", []func(*Tx) error{proposes("1")}, "1", map[string]ImageState{"1": ImageCandidate}},
			{"the refused one again", []func(*Tx) error{proposes("1"), refuses("1", "image_refused")}, "1",
				map[string]ImageState{"1": ImageRefused}},
			{"the one in force again, after another", []func(*Tx) error{serves("1"), proposes("2")}, "1",
				map[string]ImageState{"1": ImageInForce, "2": ImageLeaving}},
			{"the previous one again, after another", []func(*Tx) error{serves("1"), serves("2"), proposes("3")}, "1",
				map[string]ImageState{"1": ImagePrevious, "2": ImageInForce, "3": ImageLeaving}},
			{"one that was leaving", []func(*Tx) error{proposes("1"), proposes("2")}, "1",
				map[string]ImageState{"1": ImageCandidate, "2": ImageLeaving}},
		} {
			s := enter(t.T, Open, t.TempDir())
			update(t.T, s, inOrder(inOrder(test.before...), proposes(test.digest)))
			stand(t.T, s, test.name, test.want)
		}
	})
}

// TestAnImageThatComesBackBeginsAgain: what was known of it was of another turn,
// so it needs its proof again.
func TestAnImageThatComesBackBeginsAgain(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		update(t.T, s, inOrder(serves("1"), finishes("1"), serves("2"), finishes("2")))
		stand(t.T, s, "before", map[string]ImageState{"1": ImageLeaving, "2": ImageInForce})
		t.pass(time.Minute)
		update(t.T, s, proposes("1"))
		same(t.T, "the image", all(t.T, s)[java+"@1"],
			Image{Reference: java, Digest: "1", State: ImageCandidate, StateAt: now()})
		// One that is in its place already keeps all that is known of it.
		update(t.T, s, serves("3"))
		before := all(t.T, s)
		t.pass(time.Minute)
		update(t.T, s, inOrder(proposes("2"), proposes("3")))
		same(t.T, "the previous one and the one in force", all(t.T, s), before)
	})
}

func TestARefusedImageSaysSinceWhenAndItsLastTrial(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		first := now()
		update(t.T, s, inOrder(serves("1"), proposes("2"), proves("2"), refuses("2", "image_refused")))
		t.pass(24 * time.Hour)
		update(t.T, s, refuses("2", "image_refused"))
		i := all(t.T, s)[java+"@2"]
		same(t.T, "why", i.Trouble, Trouble{"image_refused", "it has no Docker", first})
		same(t.T, "its last trial", i.StateAt, now())
		if !i.ProvedAt.IsZero() {
			t.Errorf("it was refused, and a proof stays from %s", i.ProvedAt)
		}

		t.pass(24 * time.Hour)
		update(t.T, s, inOrder(proves("2"), putsInForce("2")))
		if i := all(t.T, s)[java+"@2"]; i.State != ImageInForce || i.Trouble != (Trouble{}) {
			t.Errorf("then it passes, and is %s with %+v", i.State, i.Trouble)
		}
	})
}

func TestATroubleOfAnImageLeavesItInItsPlace(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		missing := func(text string) func(*Tx) error {
			return func(tx *Tx) error { return tx.ImageTrouble(java, "1", "image_missing", text) }
		}
		first := now()
		update(t.T, s, inOrder(serves("1"), missing("the registry answers 401")))
		t.pass(time.Minute)
		update(t.T, s, missing("the registry answers 503"))
		i := all(t.T, s)[java+"@1"]
		same(t.T, "what is wrong", i.Trouble, Trouble{"image_missing", "the registry answers 503", first})
		same(t.T, "its state", i.State, ImageInForce)
		same(t.T, "since when it has it", i.StateAt, first)
		update(t.T, s, func(tx *Tx) error { return tx.ImageMended(java, "1") })
		same(t.T, "once it is mended", all(t.T, s)[java+"@1"].Trouble, Trouble{})
	})
}

// besides puts two images of another name in force, one after the other.
func besides(tx *Tx) error {
	for _, digest := range []string{"1", "2"} {
		if err := errors.Join(tx.ProposeImage(github, digest, "", time.Time{}),
			tx.ImageProved(github, digest, "2.339.1"), tx.PutInForce(github, digest)); err != nil {
			return err
		}
	}
	return nil
}

// TestTheWayBackIsAnImageThatFinishedAJob: one that only passed its proof may
// fail with every job, and then the way back from the next would lead to it.
// Those of another name stay in their places, also with the same digests.
func TestTheWayBackIsAnImageThatFinishedAJob(t *testing.T) {
	for _, test := range []struct {
		name  string
		steps []func(*Tx) error
		want  map[string]ImageState
	}{
		{"the first has none", []func(*Tx) error{serves("1")}, map[string]ImageState{"1": ImageInForce}},
		{"it is the one before", []func(*Tx) error{serves("1"), finishes("1"), serves("2")},
			map[string]ImageState{"1": ImagePrevious, "2": ImageInForce}},
		{"it is the one before, with no job, for want of another", []func(*Tx) error{serves("1"), serves("2")},
			map[string]ImageState{"1": ImagePrevious, "2": ImageInForce}},
		{"it is an older one, when the one before had no job",
			[]func(*Tx) error{serves("1"), finishes("1"), serves("2"), serves("3")},
			map[string]ImageState{"1": ImagePrevious, "2": ImageLeaving, "3": ImageInForce}},
		{"it leaves after a job of the one in force", []func(*Tx) error{serves("1"), serves("2"), finishes("2")},
			map[string]ImageState{"1": ImageLeaving, "2": ImageInForce}},
		{"it stays after a late job of its own", []func(*Tx) error{serves("1"), serves("2"), finishes("1")},
			map[string]ImageState{"1": ImagePrevious, "2": ImageInForce}},
		{"it stays after a late job of another",
			[]func(*Tx) error{serves("1"), finishes("1"), serves("2"), serves("3"), finishes("2")},
			map[string]ImageState{"1": ImagePrevious, "2": ImageLeaving, "3": ImageInForce}},
		{"a job of a former turn does not count for the next",
			[]func(*Tx) error{serves("1"), finishes("1"), serves("2"), goesBack("2"), finishes("2"), serves("2"), serves("3")},
			map[string]ImageState{"1": ImagePrevious, "2": ImageLeaving, "3": ImageInForce}},
		{"it is there still when its name has it again, and the one in force fails",
			[]func(*Tx) error{serves("1"), finishes("1"), serves("2"), proposes("1"), goesBack("2")},
			map[string]ImageState{"1": ImageInForce, "2": ImageRefused}},
		{"it is put in force when its name has it again, with no other proof",
			[]func(*Tx) error{serves("1"), finishes("1"), serves("2"), proposes("1"), putsInForce("1")},
			map[string]ImageState{"1": ImageInForce, "2": ImageLeaving}},
	} {
		s := enter(t, Open, t.TempDir())
		update(t, s, besides)
		update(t, s, inOrder(test.steps...))
		stand(t, s, test.name, test.want)
		former, present := all(t, s)[github+"@1"].State, all(t, s)[github+"@2"].State
		if former != ImagePrevious || present != ImageInForce {
			t.Errorf("%s: the images of another name are %s and %s", test.name, former, present)
		}
	}
}

func TestTheFormerImageComesBack(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := enter(t.T, Open, t.TempDir())
		proved := now()
		update(t.T, s, inOrder(serves("1"), finishes("1"), serves("2")))
		fails := func(digest string, want int) {
			t.Helper()
			update(t.T, s, func(tx *Tx) error {
				n, err := tx.ImageFailed(java, digest)
				if n != want {
					t.Errorf("%d starts in %s failed in a row; want %d", n, digest, want)
				}
				return err
			})
		}
		fails("1", 1) // it began before the other was put in force
		fails("2", 1)
		fails("2", 2)
		update(t.T, s, func(tx *Tx) error { return tx.ImageWorked(java, "2") })
		fails("2", 1)
		fails("2", 2)
		fails("2", 3)
		t.pass(time.Minute)
		update(t.T, s, goesBack("2"))
		images := all(t.T, s)
		same(t.T, "why the other failed", images[java+"@2"].Trouble, Trouble{"start_failing", "3 starts failed", now()})
		if i := images[java+"@2"]; i.State != ImageRefused || !i.ProvedAt.IsZero() {
			t.Errorf("the other is %s, and its proof is of %s", i.State, i.ProvedAt)
		}
		same(t.T, "the former one", images[java+"@1"], Image{Reference: java, Digest: "1", Version: "2.339.1",
			State: ImageInForce, StateAt: now(), ProvedAt: proved})

		update(t.T, s, inOrder(proves("2"), putsInForce("2")))
		fails("2", 1) // those of its last turn are not counted
	})
}

// TestARefusedImageGivesItsPlaceToTheNext: a name tells one refusal, the last.
func TestARefusedImageGivesItsPlaceToTheNext(t *testing.T) {
	waits := inOrder(serves("1"), serves("2"), proposes("3"), proves("3"))
	for _, test := range []struct {
		name  string
		steps func(*Tx) error
		want  map[string]ImageState
	}{
		{"one waits while another fails", goesBack("2"),
			map[string]ImageState{"1": ImageInForce, "2": ImageRefused, "3": ImageCandidate}},
		{"and is refused too", inOrder(goesBack("2"), refuses("3", "image_refused")),
			map[string]ImageState{"1": ImageInForce, "2": ImageLeaving, "3": ImageRefused}},
		{"and is put in force", inOrder(goesBack("2"), putsInForce("3")),
			map[string]ImageState{"1": ImagePrevious, "2": ImageLeaving, "3": ImageInForce}},
		{"and the refused one passes before it", inOrder(goesBack("2"), proves("2"), putsInForce("2")),
			map[string]ImageState{"1": ImagePrevious, "2": ImageInForce, "3": ImageCandidate}},
		{"one was refused, and then another fails", inOrder(refuses("3", "image_refused"), goesBack("2")),
			map[string]ImageState{"1": ImageInForce, "2": ImageRefused, "3": ImageLeaving}},
	} {
		s := enter(t, Open, t.TempDir())
		update(t, s, inOrder(waits, test.steps))
		stand(t, s, test.name, test.want)
	}
}

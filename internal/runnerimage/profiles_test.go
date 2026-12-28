// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

var errSpoilt = fmt.Errorf("the profile %w: Docker does not begin", ErrProfile)

// share are profiles whose image has the same reference.
func share(names ...string) (all []Profile) {
	for _, name := range names {
		all = append(all, Profile{Name: name, Image: java})
	}
	return all
}

// TestProfilesWithOneReferenceShareOneImage, which is pulled once and checked as each of them. The first
// does not wait for the others.
func TestProfilesWithOneReferenceShareOneImage(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.checking(lasting(10 * time.Minute))
		w.serve(share("small", "large")...)
		w.wait(11 * time.Minute)
		w.gives("small", "first")
		w.gives("large", "")
		w.wait(10 * time.Minute)
		w.gives("small", "first")
		w.gives("large", "first")
		w.checkedWere("first for small", "first for large")
		if n := w.engine.Calls(enginetest.Pull); n != 1 {
			w.Errorf("it was pulled %d times", n)
		}
	})
}

// TestWhatOneProfileAsksStopsNoOther of the same image: no job of the first one would work in it, and it
// has none and says why, until it works. Nothing is said against an image in which others work, also when it
// lacks what this one needs. A machine that fails its next check says nothing of either.
func TestWhatOneProfileAsksStopsNoOther(t *testing.T) {
	for name, c := range map[string]struct {
		wrong     error
		code, row string
		again     time.Duration // after which it is tried again
	}{
		"it spoils its jobs":             {errSpoilt, "profile_invalid", "java current", time.Minute / 2},
		"the image lacks what it needs":  {errNoDocker, "profile_invalid", "java current", day},
		"the machine could not check it": {errNoNetwork, "image_unchecked", "java current image_unchecked", time.Minute / 2},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				w.publish(java, "java")
				fails := []error{c.wrong, errNoNetwork}
				w.checkingAs(func(_ context.Context, profile, _ string) (string, error) {
					if profile != "one" || len(fails) == 0 {
						return version, nil
					}
					err := fails[0]
					fails = fails[1:]
					return "", err
				})
				w.serve(share("one", "two", "three")...)
				for _, later := range []time.Duration{time.Second, c.again} {
					w.wait(later)
					w.has(c.row)
					w.gives("one", "")
					w.gives("two", "java")
					w.gives("three", "java")
					if why := w.keeper.Missing("one"); why.Code != c.code || !strings.Contains(why.Message, c.wrong.Error()) {
						w.Errorf("the first profile says %+v", why)
					}
				}
				w.wait(time.Minute)
				w.gives("one", "java")
				w.has("java current")
				w.checkedWere("java for one", "java for two", "java for three", "java for one", "java for one")
			})
		})
	}
}

// TestWhatAProfileSpoilsIsToldOfNoOther, also while the book does not take that the image serves that one.
func TestWhatAProfileSpoilsIsToldOfNoOther(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "java")
		w.checkingAs(func(ctx context.Context, profile, _ string) (string, error) {
			if profile == "one" {
				return "", errSpoilt
			}
			return version, after(ctx, time.Minute)
		})
		w.serve(share("one", "two")...)
		w.wait(30 * time.Second)
		w.book.Break(statetest.Writes, statetest.Always(errors.New("the disk is full")))
		w.wait(time.Minute)
		one, two := w.keeper.Missing("one"), w.keeper.Missing("two")
		if one.Code != "profile_invalid" || strings.Contains(two.Message, "Docker does not begin") {
			w.Errorf("the first says %+v, and the second %+v", one, two)
		}
	})
}

// TestTheNextControllerSaysNothingOfAProfile before it tried that one: its row says what was found of the
// other, which may be corrected by now.
func TestTheNextControllerSaysNothingOfAProfile(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "java")
		w.checkingAs(func(_ context.Context, profile, _ string) (string, error) {
			return "", fmt.Errorf("the profile %s %w", profile, ErrProfile)
		})
		w.serve(share("one", "two")...)
		w.wait(time.Second)
		w.has("java candidate profile_invalid")
		w.checking(lasting(10 * time.Minute))
		w.restart(share("one", "two")...)
		w.wait(time.Minute)
		w.has("java candidate profile_invalid")
		if why := w.keeper.Missing("two"); why.Code != "" {
			w.Errorf("the second says %+v", why)
		}
	})
}

// TestThoseThatFailHoldUpNoOther: each profile has its first check before one of them has its second,
// however long it takes to fail. Nothing is said of the image before all had theirs.
func TestThoseThatFailHoldUpNoOther(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "java")
		w.checkingAs(func(ctx context.Context, profile, _ string) (string, error) {
			if profile == "works" {
				return version, nil
			}
			return "", errors.Join(after(ctx, 6*time.Minute), errSpoilt)
		})
		w.serve(share("one", "two", "works")...)
		w.wait(7 * time.Minute)
		w.has("java candidate")
		w.wait(6 * time.Minute)
		w.gives("works", "java")
	})
}

// TestANewImageInWhichNoProfileWorks stays out of force and says why, once in the log too, and the one
// before goes on.
func TestANewImageInWhichNoProfileWorks(t *testing.T) {
	play(t, func(w *world) {
		w.first()
		w.publish(java, "second")
		w.checking(refusing(errSpoilt))
		w.wait(2 * time.Hour)
		w.gives("java", "first")
		w.has("first current", "second candidate profile_invalid")
		if r := w.row("second"); !strings.Contains(r.Message, "Docker does not begin") || w.logged("Docker does not begin") != 1 {
			w.Errorf("the row says %+v, and the log\n%s", r.ErrorInfo, w.log.String())
		}
		w.checking(lasting(0))
		w.wait(time.Hour)
		w.gives("java", "second")
		w.has("first previous", "second current")
	})
}

// TestANewImageWaitsForEachProfile that the one in force serves: with it they would have none until it
// was checked as them too.
func TestANewImageWaitsForEachProfile(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(share("one", "two")...)
		w.wait(time.Minute)
		w.checking(lasting(10 * time.Minute))
		w.publish(java, "second")
		w.wait(time.Hour + 15*time.Minute)
		w.checkedWere("first for one", "first for two", "second for one", "second for two")
		w.gives("one", "first")
		w.gives("two", "first")
		w.wait(5 * time.Minute)
		w.gives("one", "second")
		w.gives("two", "second")
	})
}

// TestAProfileThatANewImageDoesNotServe goes on in the one before only while nobody knows whether its jobs
// work in the new one. Once they do not it has none, or nobody would hear that it runs in an old one.
func TestAProfileThatANewImageDoesNotServe(t *testing.T) {
	for want, wrong := range map[string]error{"first": errNoNetwork, "": errSpoilt} {
		play(t, func(w *world) {
			w.publish(java, "first")
			w.serve(share("one", "two")...)
			w.wait(time.Minute)
			w.publish(java, "second")
			w.checkingAs(func(_ context.Context, profile, _ string) (string, error) {
				if profile == "two" {
					return "", wrong
				}
				return version, nil
			})
			w.wait(61 * time.Minute)
			w.gives("one", "second")
			w.gives("two", want)
		})
	}
}

// TestNoProfileLosesItsImageByTheMachine: a third image is to take the place of the second, in which no job
// finished yet, and this machine fails its check as one profile. The way back serves that one then, once it was
// checked again after a restart. While that fails too the second stays in force.
func TestNoProfileLosesItsImageByTheMachine(t *testing.T) {
	for name, c := range map[string]struct {
		fails    []string // as the second profile
		one, two string
	}{
		"in the new one": {[]string{"third"}, "third", "first"},
		"in the two":     {[]string{"third", "first"}, "second", "second"},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				w.publish(java, "first")
				w.serve(share("one", "two")...)
				w.wait(time.Minute)
				w.publish(java, "second")
				w.wait(time.Hour)
				w.restart(share("one", "two")...)
				w.wait(time.Minute)
				w.publish(java, "third")
				w.checkingAs(func(_ context.Context, profile, image string) (string, error) {
					if profile == "two" && slices.Contains(c.fails, image) {
						return "", errNoNetwork
					}
					return version, nil
				})
				w.wait(2 * time.Hour)
				w.gives("one", c.one)
				w.gives("two", c.two)
			})
		})
	}
}

// TestATagThatGoesBackAfterARestart has the image before in force once this controller checked it as each
// profile, and not by what the last one found: other jobs may be asked for by now. The one of now serves
// until then.
func TestATagThatGoesBackAfterARestart(t *testing.T) {
	for name, c := range map[string]struct {
		check func(ctx context.Context, profile string) error
		later []string // what the book has five hours later
		gives string
	}{
		"no job works there any more": {func(context.Context, string) error { return errNoDocker },
			[]string{"first previous image_refused", "second current"}, "second"},
		"it serves": {func(ctx context.Context, _ string) error { return after(ctx, time.Hour) }, []string{"first current"}, "first"},
		"it cannot be checked as one of them": {func(_ context.Context, profile string) error {
			return map[string]error{"two": errNoNetwork}[profile]
		}, []string{"first previous image_unchecked", "second current"}, "second"},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				first := w.publish(java, "first")
				w.serve(share("one", "two")...)
				w.wait(time.Minute)
				w.publish(java, "second")
				w.wait(time.Hour)
				w.checkingAs(func(ctx context.Context, profile, image string) (string, error) {
					if image == "first" {
						return version, c.check(ctx, profile)
					}
					return version, nil
				})
				w.restart(share("one", "two")...)
				w.wait(time.Minute)
				w.engine.Retag(java, first)
				w.wait(90 * time.Minute)
				w.gives("one", "second")
				w.gives("two", "second")
				w.wait(210 * time.Minute)
				w.has(c.later...)
				w.gives("one", c.gives)
				w.gives("two", c.gives)
				w.checking(lasting(time.Hour)) // The next controller says the same until it has tried them.
				w.restart(share("one", "two")...)
				w.wait(time.Minute)
				w.has(c.later...)
			})
		})
	}
}

// TestAnImageFailsOnceItFailedAsEachProfile, and says how it did as each one. While one of them
// could not tell, nothing is known of the image. While one spoils itself, the image waits and says what it
// lacks, since correcting the profile would not mend it.
func TestAnImageFailsOnceItFailedAsEachProfile(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "java")
		two := []error{errNoNetwork, errSpoilt}
		w.checkingAs(func(_ context.Context, profile, _ string) (string, error) {
			if profile == "two" && len(two) > 0 {
				says := two[0]
				two = two[1:]
				return "", says
			}
			return "", fmt.Errorf("%w: no dockerd for %s", ErrUnfit, profile)
		})
		w.serve(share("one", "two")...)
		w.wait(time.Second)
		w.has("java candidate image_unchecked")
		w.wait(30 * time.Second)
		w.has("java candidate image_refused")
		w.wait(time.Minute)
		w.has("java failed image_refused")
		for _, profile := range []string{"one", "two"} {
			why := w.keeper.Missing(profile)
			if why.Code != "image_refused" || !strings.Contains(why.Message, "no dockerd for one") || !strings.Contains(why.Message, "no dockerd for two") {
				w.Errorf("%s says %+v", profile, why)
			}
		}
	})
}

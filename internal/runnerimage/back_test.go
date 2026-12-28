// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"cmp"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
)

// TestThreeFailedStartsGoBack to the image that finished a job. The tag still has the one that
// failed, which is tried again when a day went by.
func TestThreeFailedStartsGoBack(t *testing.T) {
	play(t, func(w *world) {
		w.second()
		w.fails("second", 2)
		w.wait(time.Minute)
		w.gives("java", "second")
		w.fails("second", 1)
		w.wait(time.Minute)
		w.gives("java", "first")
		w.wait(3 * time.Hour)
		w.has("first current", "second failed start_failing")
		w.checkedWere("first for java", "second for java")
		w.stop()
		w.book.put = -day
		w.serve(ofJava)
		w.has("first previous", "second current")
	})
}

// TestTheOnlyImageStaysHoweverItsStartsFail, since there is nothing to go back to.
func TestTheOnlyImageStaysHoweverItsStartsFail(t *testing.T) {
	play(t, func(w *world) {
		w.first()
		w.fails("first", 20)
		w.wait(time.Hour)
		w.gives("java", "first")
		w.has("first current")
	})
}

// TestTheWayBackIsHadAgainBeforeItIsTaken: the image before was removed from the machine.
func TestTheWayBackIsHadAgainBeforeItIsTaken(t *testing.T) {
	play(t, func(w *world) {
		first, _ := w.second()
		w.asking(slow(enginetest.Pull, 10*time.Minute))
		w.prune(first)
		w.fails("second", 3)
		w.wait(9 * time.Minute)
		w.gives("java", "second")
		w.wait(3 * time.Minute)
		w.gives("java", "first")
	})
}

// TestAPullIsLeftWithItsImage: a job finishes in the image in force, which needs no way back any more. A
// pull that went on would leave on the machine what no row names, and nobody would remove it.
func TestAPullIsLeftWithItsImage(t *testing.T) {
	play(t, func(w *world) {
		first, _ := w.second()
		w.asking(slow(enginetest.Pull, 10*time.Minute))
		w.prune(first)
		w.wait(2 * time.Minute)
		w.finishes("second")
		w.wait(15 * time.Minute)
		w.has("second current")
		w.machine("second")
	})
}

// TestTheImageBeforeServesWhileTheOneInForceIsMissing: it is the way back, and is here. The row
// of the one in force says that it is not, and it serves again once it is.
func TestTheImageBeforeServesWhileTheOneInForceIsMissing(t *testing.T) {
	play(t, func(w *world) {
		_, second := w.second()
		mend := w.engine.Break(enginetest.Pull, enginetest.Always(errors.New("503 from the registry")))
		w.prune(second)
		w.wait(time.Minute)
		w.gives("java", "first")
		w.restart(ofJava)
		w.wait(3 * time.Hour)
		w.gives("java", "first")
		w.has("first previous", "second current registry_failing")
		mend()
		w.wait(time.Hour)
		w.gives("java", "second")
		w.has("first previous", "second current")
		w.checkedWere("first for java", "second for java", "first for java", "second for java") // each controller, its own
	})
}

// TestTheWayBackComesWhenTheOneInForceCannot: both were removed, and the registry has the one
// before alone.
func TestTheWayBackComesWhenTheOneInForceCannot(t *testing.T) {
	play(t, func(w *world) {
		first, second := w.second()
		w.asking(func(_ context.Context, call enginetest.Call, name string) error {
			if call == enginetest.Pull && name == second {
				return errors.New("manifest unknown")
			}
			return nil
		})
		w.prune(first)
		w.prune(second)
		w.wait(3 * time.Minute)
		w.gives("java", "first")
		w.has("first previous", "second current registry_failing")
	})
}

// TestAnImageThatWorksIsFoundBesideOneThatDoesNot: after a restart no job begins on this machine in the image in
// force, and each try takes minutes to say so. The way back, or the image that the tag has by now, waits until that
// one was tried once as each profile, and not for its later tries.
func TestAnImageThatWorksIsFoundBesideOneThatDoesNot(t *testing.T) {
	for works, broken := range map[string]string{"first": "second", "second": "first"} {
		t.Run(works, func(t *testing.T) {
			play(t, func(w *world) {
				w.publish(java, "first")
				w.serve(share("one", "two", "three")...)
				w.wait(time.Minute)
				w.publish(java, "second")
				if broken == "second" {
					w.wait(time.Hour)
				}
				w.checkingAs(func(ctx context.Context, _, image string) (string, error) {
					if image == broken {
						return "", cmp.Or(after(ctx, 4*time.Minute), errNoNetwork)
					}
					return version, nil
				})
				w.restart(share("one", "two", "three")...)
				w.wait(13 * time.Minute)
				for _, profile := range []string{"one", "two", "three"} {
					w.gives(profile, works)
				}
			})
		})
	}
}

// TestTheWayBackIsNoTroubleOnceNobodyNeedsIt, or a person would be told of it until a job has finished in the one
// in force: this machine is well again, or the tag has the other one again, also by the next controller.
func TestTheWayBackIsNoTroubleOnceNobodyNeedsIt(t *testing.T) {
	for name, needs := range map[string]func(w *world, first, second string){
		"this machine could check neither": func(w *world, _, _ string) {
			w.checking(refusing(errNoNetwork))
			w.restart(ofJava)
			w.wait(10 * time.Minute)
			w.has("first previous image_unchecked", "second current image_unchecked")
			w.checking(lasting(0))
			w.keeper.Mended()
		},
		"the tag had it": func(w *world, first, second string) {
			w.refusesAgain(first)
			w.engine.Retag(java, second)
			w.wait(time.Hour)
		},
		"the tag had it, before a restart": func(w *world, first, second string) {
			w.refusesAgain(first)
			w.engine.Retag(java, second)
			w.restart(ofJava)
		},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				first, second := w.second()
				needs(w, first, second)
				w.wait(time.Minute)
				w.has("first previous", "second current")
			})
		})
	}
}

// refusesAgain has the tag go back to the first image, in which no job works any more.
func (w *world) refusesAgain(first string) {
	w.Helper()
	w.checkingAs(func(_ context.Context, _, image string) (string, error) {
		return version, map[string]error{"first": errNoDocker}[image]
	})
	w.restart(ofJava)
	w.wait(time.Minute)
	w.engine.Retag(java, first)
	w.wait(time.Hour)
	w.has("first previous image_refused", "second current")
}

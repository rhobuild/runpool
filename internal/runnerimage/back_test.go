// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
)

// TestThreeFailedStartsGoBack to the image that finished a job. The tag still has the one that
// failed, which is tried again when a day went by.
func TestThreeFailedStartsGoBack(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		w.wait(time.Hour)
		w.fails("second", 2)
		w.wait(time.Minute)
		w.gives("java", "second")
		w.fails("second", 1)
		w.wait(time.Minute)
		w.gives("java", "first")
		w.has("first current", "second failed start_failing")
		w.wait(3 * time.Hour)
		w.has("first current", "second failed start_failing")
		w.checkedWere("first for java", "second for java")
		w.stop()
		w.book.put = -day
		w.serve(Profile{Name: "java", Image: java})
		w.has("first previous", "second current")
	})
}

// TestAnImageThatFailsAnewRestsAnew: it was refused, passed a day later, and then its starts
// failed. It rests also when the book took that and its answer was lost.
func TestAnImageThatFailsAnewRestsAnew(t *testing.T) {
	for name, lost := range map[string]bool{"": false, "with the answer lost": true} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				w.publish(java, "first")
				w.serve(Profile{Name: "java", Image: java})
				w.wait(time.Minute)
				w.publish(java, "second")
				w.checking(func(context.Context, string) (string, error) { return "", errNoDocker })
				w.wait(time.Hour)
				w.checking(func(context.Context, string) (string, error) { return version, nil })
				w.wait(day)
				w.gives("java", "second")
				came := func() bool { return true }
				if lost {
					came = w.loses("second", Failed)
				}
				w.fails("second", 3)
				w.wait(time.Hour)
				w.has("first current", "second failed start_failing")
				w.checkedWere("first for java", "second for java", "second for java")
				if !came() {
					w.Error("no answer was lost")
				}
			})
		})
	}
}

// TestTheOnlyImageStaysHoweverItsStartsFail, since there is nothing to go back to.
func TestTheOnlyImageStaysHoweverItsStartsFail(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.fails("first", 20)
		w.wait(time.Hour)
		w.gives("java", "first")
		w.has("first current")
	})
}

// TestTheWayBackIsHadAgainBeforeItIsTaken: the image before was removed from the machine.
func TestTheWayBackIsHadAgainBeforeItIsTaken(t *testing.T) {
	play(t, func(w *world) {
		first := w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		w.wait(time.Hour)
		w.asking(slow(enginetest.Pull, 10*time.Minute))
		w.prune(first)
		w.fails("second", 3)
		w.wait(9 * time.Minute)
		w.gives("java", "second")
		w.wait(3 * time.Minute)
		w.gives("java", "first")
	})
}

// TestTheWayBackSaysThatItIsMissing, while the image in force serves.
func TestTheWayBackSaysThatItIsMissing(t *testing.T) {
	play(t, func(w *world) {
		first := w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		w.wait(time.Hour)
		w.engine.Break(enginetest.Pull, enginetest.Always(errors.New("denied")))
		w.prune(first)
		w.wait(5 * time.Minute)
		w.has("first previous image_missing", "second current")
		w.gives("java", "second")
	})
}

// TestTheImageBeforeServesWhileTheOneInForceIsMissing: it is the way back, and is here. The row
// of the one in force says that it is not, and it serves again once it is.
func TestTheImageBeforeServesWhileTheOneInForceIsMissing(t *testing.T) {
	for code, wrong := range map[string]func(w *world) (mend func()){
		"image_missing": func(w *world) func() {
			return w.engine.Break(enginetest.Pull, enginetest.Always(errors.New("503 from the registry")))
		},
		"disk_low": func(w *world) func() {
			w.lower(true)
			return func() { w.lower(false) }
		},
	} {
		t.Run(code, func(t *testing.T) {
			play(t, func(w *world) {
				w.publish(java, "first")
				w.serve(Profile{Name: "java", Image: java})
				w.wait(time.Minute)
				second := w.publish(java, "second")
				w.wait(time.Hour)
				mend := wrong(w)
				w.prune(second)
				w.wait(time.Minute)
				w.gives("java", "first")
				w.has("first previous", "second current "+code)
				w.restart(Profile{Name: "java", Image: java})
				w.wait(3 * time.Hour)
				w.gives("java", "first")
				w.has("first previous", "second current "+code)
				mend()
				w.wait(time.Hour)
				w.gives("java", "second")
				w.has("first previous", "second current")
				w.checkedWere("first for java", "second for java")
			})
		})
	}
}

// TestTheOneInForceComesBeforeTheWayBack when both were removed, since the jobs wait for it.
func TestTheOneInForceComesBeforeTheWayBack(t *testing.T) {
	play(t, func(w *world) {
		first := w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		second := w.publish(java, "second")
		w.wait(time.Hour)
		w.asking(slow(enginetest.Pull, 10*time.Minute))
		w.prune(first)
		w.prune(second)
		w.wait(12 * time.Minute)
		w.gives("java", "second")
		w.machine("second")
		w.wait(10 * time.Minute)
		w.machine("first", "second")
	})
}

// TestAPullIsLeftWithItsImage: the way back is being pulled when a job finishes in the image in
// force, which needs none any more. Nothing is told of how it ended.
func TestAPullIsLeftWithItsImage(t *testing.T) {
	play(t, func(w *world) {
		first := w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		w.wait(time.Hour)
		var ended atomic.Bool
		w.asking(func(ctx context.Context, call enginetest.Call, _ string) error {
			if call == enginetest.Pull {
				<-ctx.Done()
				ended.Store(true)
				return errors.New("the pull was stopped")
			}
			return nil
		})
		w.prune(first)
		w.wait(2 * time.Minute)
		w.finishes("second")
		w.wait(time.Minute)
		if !ended.Load() || w.logged("level=WARN") > 0 {
			w.Errorf("the pull ended: %t, and it says\n%s", ended.Load(), w.log.String())
		}
		w.wait(2 * time.Minute)
		w.has("second current")
	})
}

// TestTheWayBackComesWhenTheOneInForceCannot: both were removed, and the registry has the one
// before alone, or the disk has room for that one alone.
func TestTheWayBackComesWhenTheOneInForceCannot(t *testing.T) {
	for code, cannot := range map[string]func(ctx context.Context, w *world) error{
		"image_missing": func(context.Context, *world) error { return errors.New("manifest unknown") },
		"disk_low": func(ctx context.Context, w *world) error {
			w.lower(true)
			<-ctx.Done()
			w.lower(false)
			return ctx.Err()
		},
	} {
		t.Run(code, func(t *testing.T) {
			play(t, func(w *world) {
				first := w.publish(java, "first")
				w.serve(Profile{Name: "java", Image: java})
				w.wait(time.Minute)
				second := w.publish(java, "second")
				w.wait(time.Hour)
				w.asking(func(ctx context.Context, call enginetest.Call, name string) error {
					if call == enginetest.Pull && name == second {
						return cannot(ctx, w)
					}
					return nil
				})
				w.prune(first)
				w.prune(second)
				w.wait(3 * time.Minute)
				w.gives("java", "first")
				w.has("first previous", "second current "+code)
			})
		})
	}
}

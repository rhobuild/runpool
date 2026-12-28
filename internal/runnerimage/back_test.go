// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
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
		w.checkedWere("first for java", "second for java")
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

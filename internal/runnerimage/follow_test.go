// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
)

func TestAnImageServesOnceItPassedItsCheck(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "first")
		w.checking(lasting(time.Hour))
		w.serve(ofJava)
		w.wait(59 * time.Minute)
		w.has("first candidate")
		w.gives("java", "")
		if why := w.keeper.Missing("java"); why.Code != "" {
			w.Errorf("while it is checked it says %+v", why)
		}
		w.wait(2 * time.Minute)
		w.has("first current")
		if got, is := w.keeper.Of("java"); !is || got != (Image{java, digestOf(pinned), version}) {
			w.Errorf("it gives %+v, %t", got, is)
		}
		w.gives("another", "")
	})
}

// TestATagIsAskedEachHour, and what has a digest is never asked, since that never moves.
func TestATagIsAskedEachHour(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(node, "node")
		w.publish(java, "java")
		w.serve(Profile{Name: "node", Image: pinned})
		w.wait(3 * time.Hour)
		w.gives("node", "node")
		if n := w.engine.Calls(enginetest.Digest); n != 0 {
			w.Errorf("a digest was asked %d times", n)
		}
		w.restart(ofJava)
		w.wait(3*time.Hour + time.Minute)
		if n := w.engine.Calls(enginetest.Digest); n != 4 {
			w.Errorf("a tag was asked %d times in three hours", n)
		}
		w.checkedWere("node for node", "java for java")
	})
}

// TestAReleaseServesWithTheImageBefore until the one that it brings passed.
func TestAReleaseServesWithTheImageBefore(t *testing.T) {
	play(t, func(w *world) {
		w.parts.Default = w.publish("runners.test/runner:1", "first")
		w.serve(Profile{Name: "small"})
		w.wait(time.Minute)
		w.gives("small", "first")
		w.parts.Default = w.publish("runners.test/runner:2", "second")
		w.checking(lasting(time.Hour))
		w.restart(Profile{Name: "small"})
		w.gives("small", "first")
		w.has("first current", "second candidate")
		w.wait(time.Hour)
		w.gives("small", "second")
	})
}

// TestADigestThatPassedServesByEachName: the file pins the image that its tag has already. The
// bytes are the same, so nothing is to be checked again, and the profile has no moment with none.
func TestADigestThatPassedServesByEachName(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.first()
		w.checking(lasting(5 * time.Hour))
		w.restart(Profile{Name: "java", Image: java + "@" + digestOf(pinned)})
		w.gives("java", "first")
		if got, _ := w.keeper.Of("java"); got.RunnerVersion != version {
			w.Errorf("its runner is %q", got.RunnerVersion)
		}
		w.checkedWere("first for java")
	})
}

// TestATagThatGoesBack finds the image of before with its check, while it is the way back. The other one
// leaves the machine each time.
func TestATagThatGoesBack(t *testing.T) {
	play(t, func(w *world) {
		first := w.first()
		w.finishes("first")
		second := w.publish(java, "second")
		w.wait(time.Hour)
		w.engine.Retag(java, first)
		w.wait(time.Hour)
		w.gives("java", "first")
		w.checkedWere("first for java", "second for java")
		// The second one ran no job, so nothing goes back to it.
		w.wait(5 * time.Minute)
		w.has("first current")
		w.machine("first")
		w.engine.Retag(java, second)
		w.wait(time.Hour)
		w.engine.Retag(java, first)
		w.wait(time.Hour + 5*time.Minute)
		w.has("first current")
		w.machine("first")
		// One that never came has nothing left to say.
		w.engine.Break(enginetest.Pull, enginetest.Always(engine.ErrNotFound))
		w.publish(java, "third")
		w.wait(time.Hour)
		w.has("first current", "third candidate registry_failing")
		w.engine.Retag(java, first)
		w.wait(time.Hour)
		w.has("first current")
	})
}

// TestATagThatMovesEachHourStillAdvances, though each of its images takes longer to be here, also when
// it comes at the second try alone, or longer to be checked.
func TestATagThatMovesEachHourStillAdvances(t *testing.T) {
	const long = 80*time.Minute + 30*time.Second
	for takes, slow := range map[string]struct {
		pull, check time.Duration
		fails       bool
	}{"a pull": {pull: long}, "the second pull": {pull: long, fails: true}, "a check": {check: long}} {
		t.Run(takes, func(t *testing.T) {
			play(t, func(w *world) {
				tried := map[string]bool{} // one at a time
				w.asking(func(ctx context.Context, call enginetest.Call, name string) error {
					switch {
					case call != enginetest.Pull:
						return nil
					case slow.fails && !tried[name]:
						tried[name] = true
						return errors.New("the connection was lost")
					}
					return after(ctx, slow.pull)
				})
				w.checking(lasting(slow.check))
				w.publish(java, "0")
				w.serve(ofJava)
				for n := range 10 {
					w.wait(time.Hour)
					w.publish(java, fmt.Sprint(n+1))
				}
				if got, is := w.keeper.Of("java"); !is || w.called(got.Digest) < "6" {
					w.Errorf("after ten hours it is at %q", w.called(got.Digest))
				}
			})
		})
	}
}

// TestARunnerFindsItsImage as the machine has it, and has one that is gone brought at once.
func TestARunnerFindsItsImage(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.first()
		image, _ := w.keeper.Of("java")
		if found, err := w.keeper.Find(w.Context(), image); err != nil || found.ID == "" || found.Digest != image.Digest {
			w.Errorf("it found %+v, %v", found, err)
		}
		w.prune(pinned)
		if _, err := w.keeper.Find(w.Context(), image); !errors.Is(err, engine.ErrNotFound) {
			w.Errorf("one that was removed gave %v", err)
		}
		w.gives("java", "") // until it is here
		w.wait(0)
		w.gives("java", "first")
	})
}

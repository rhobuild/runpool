// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
)

// TestEachStepMayBeCut: the controller is stopped in it, or it gives an error, and in both cases
// it was done or it was not. The end is the same, and no image is checked again that the rows
// say has passed.
func TestEachStepMayBeCut(t *testing.T) {
	for _, how := range []cut{{"stopped before it", false, true}, {"stopped after it", true, true}, {"refused", false, false}, {"done, with its answer lost", true, false}} {
		t.Run(how.name, func(t *testing.T) {
			steps := 0
			for n := 0; n <= steps && !t.Failed(); n++ { // the first time nothing is cut, and the steps are counted
				play(t, func(w *world) {
					came := how.at(w, n)
					days(w)
					if n == 0 {
						steps = came()
					}
					w.has("second current", "third failed start_failing")
					w.gives("java", "second")
					w.machine("second", "third")
					for one, times := range map[string]int{"first for java": 1, "second for java": 1, "third for java": 2} {
						if checks := w.checkedTimes(one); checks < times || checks > times+1 || n == 0 && checks > times {
							w.Errorf("it was checked %d times: %s", checks, one)
						}
					}
					if w.Failed() {
						w.Fatalf("this was at step %d of %d:\n%s", n, steps, w.log.String())
					}
				})
			}
			if steps < 15 {
				t.Fatalf("the days have %d steps", steps)
			}
		})
	}
}

// days is a tag that moves twice, with a job in the second image and none in the third. That one is
// refused first, and passes when its day went by. Each controller asks the tag as it begins.
func days(w *world) {
	goes := func() {
		w.stop()
		w.serve(Profile{Name: "java", Image: java})
		for range 4 {
			w.wait(time.Minute)
			if w.dead.Swap(false) {
				w.restart(Profile{Name: "java", Image: java})
			}
		}
	}
	w.publish(java, "first")
	w.serve()
	goes()
	w.publish(java, "second")
	goes()
	w.finishes("second")
	goes()
	w.publish(java, "third")
	w.checking(func(context.Context, string) (string, error) { return "", errNoDocker })
	goes()
	w.checking(func(context.Context, string) (string, error) { return version, nil })
	w.book.put = -day
	goes()
	w.book.put = 0
	w.fails("third", 3)
	for range 4 {
		w.wait(time.Minute)
	}
	goes()
}

// cut is how one step goes wrong.
type cut struct {
	name       string
	done, dies bool
}

// at cuts one of the steps of the controller, and counts them.
func (c cut) at(w *world, n int) (came func() int) {
	var count atomic.Int64
	w.taking(func(ctx context.Context, step func(ctx context.Context) error) error {
		if count.Add(1) != int64(n) {
			return step(ctx)
		}
		err := errors.New("the step was cut")
		if c.done {
			err = cmp.Or(step(ctx), err)
		}
		if c.dies {
			w.dead.Store(true)
			w.kill()
		}
		return err
	})
	return func() int { return int(count.Load()) }
}

// TestItGoesOnWithNoNewCheck after a restart, also from a candidate that waits for its check.
func TestItGoesOnWithNoNewCheck(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		profiles := []Profile{{Name: "java", Image: java}}
		w.serve(profiles...)
		w.wait(time.Minute)
		w.restart(profiles...)
		w.gives("java", "first")
		w.checkedWere("first for java")
		w.publish(java, "second")
		w.checking(func(ctx context.Context, _ string) (string, error) { return version, after(ctx, time.Hour) })
		w.wait(90 * time.Minute)
		// The registry does not answer the next controller, which has the image all the same.
		w.engine.Break(enginetest.Digest, enginetest.Always(engine.ErrNotFound))
		w.restart(profiles...)
		w.gives("java", "first")
		w.wait(61 * time.Minute)
		w.gives("java", "second")
		w.checkedWere("first for java", "second for java", "second for java")
		if n := w.engine.Calls(enginetest.Pull); n != 2 {
			w.Errorf("it pulled %d times", n)
		}
	})
}

// TestAStopWaitsForWhatWasBegun, and what it cuts is told as no trouble.
func TestAStopWaitsForWhatWasBegun(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "java")
		var over atomic.Bool
		w.checking(func(ctx context.Context, _ string) (string, error) {
			<-ctx.Done()
			err := after(w.Context(), 10*time.Second) // while its runner is removed
			over.Store(true)
			return "", errors.Join(err, ctx.Err())
		})
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Second)
		w.asking(slow(enginetest.Image, 5*time.Second))
		w.wait(time.Minute)
		w.stop()
		if !over.Load() {
			w.Error("the check goes on after the end")
		}
		for _, err := range w.passed() {
			if err != nil {
				w.Errorf("a pass gave %v", err)
			}
		}
		if n := w.logged("level=WARN"); n > 0 {
			w.Errorf("a stop was told as a trouble:\n%s", w.log.String())
		}
	})
}

// TestWhatAControllerSaidHolds after a restart, until the next one tried again.
func TestWhatAControllerSaidHolds(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "java")
		w.publish(node, "node")
		tools := w.publish("registry.test/tools:1", "tools")
		profiles := []Profile{{Name: "java", Image: java}, {Name: "node", Image: node}, {Name: "tools", Image: tools}}
		w.checking(func(_ context.Context, image string) (string, error) {
			if image == "java" {
				return "", errors.New("no network could be made")
			}
			return version, nil
		})
		w.serve(profiles...)
		w.engine.Break(enginetest.Digest, enginetest.Always(errors.New("503 from the registry")))
		pulls := w.engine.Break(enginetest.Pull, enginetest.Always(errors.New("denied")))
		w.prune(tools)
		w.wait(time.Hour)
		w.has("java candidate image_unchecked", "node current registry_failing", "tools current image_missing")
		w.checking(func(ctx context.Context, _ string) (string, error) { return version, after(ctx, time.Hour) })
		mend := w.engine.Break(enginetest.Digest, enginetest.Never())
		pulls()
		pulls = w.engine.Break(enginetest.Pull, enginetest.Never())
		w.restart(profiles...)
		w.wait(50 * time.Second)
		w.has("java candidate image_unchecked", "node current registry_failing", "tools current image_missing")
		if why := w.keeper.Missing("tools"); why.Code != "image_missing" || !strings.Contains(why.Message, "denied") {
			w.Errorf("it says %+v", why)
		}
		mend()
		w.wait(3 * time.Hour) // until the pull that hangs is ended
		pulls()
		w.wait(2 * time.Hour)
		w.has("java current", "node current", "tools current")
	})
}

// TestAFailedImageIsTriedWhileItsRegistryIsSilent: the day of the row went by, and the image is here.
func TestAFailedImageIsTriedWhileItsRegistryIsSilent(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		w.wait(time.Hour)
		w.fails("second", 3)
		w.wait(time.Minute)
		w.engine.Break(enginetest.Digest, enginetest.Always(errors.New("503")))
		w.restart(Profile{Name: "java", Image: java})
		w.wait(23 * time.Hour)
		w.gives("java", "first")
		w.wait(2 * time.Hour)
		w.gives("java", "second")
	})
}

// TestAReasonThatTheBookChanges is written once: what it gives back may be shorter, or have another
// rune in the place of a broken one.
func TestAReasonThatTheBookChanges(t *testing.T) {
	for name, text := range map[string]string{
		"a broken rune": "it said \xff and ended", "a rune with no form": "a\x00b", "a long text": strings.Repeat("\u00e9", 2000),
		"both": strings.Repeat("a", 1500) + "\xff", "a rune where it is cut": strings.Repeat("a", 1023) + "\u00e9 and more",
	} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				w.publish(java, "first")
				steps := cut{}.at(w, 0)
				w.checking(func(context.Context, string) (string, error) { return "", errors.New(text) })
				w.serve(Profile{Name: "java", Image: java})
				w.wait(25 * time.Second)
				if n := steps(); n != 5 { // the question, the row, the pull, the check and what it said
					w.Errorf("it took %d steps", n)
				}
				w.has("first candidate image_unchecked")
			})
		})
	}
}

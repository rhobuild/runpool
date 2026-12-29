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
// it was done or it was not. The end is the same, and each controller checks once what it serves with.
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
					for one, times := range map[string]int{"first for java": 2, "second for java": 5, "third for java": 2} {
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
		w.serve(ofJava)
		for range 4 {
			w.wait(time.Minute)
			if w.dead.Swap(false) {
				w.restart(ofJava)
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
	w.checking(refusing(errNoDocker))
	goes()
	w.checking(lasting(0))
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

// TestNoJobBeginsBeforeAnImageIsCheckedAgain by each controller: what its profiles give to a job, and what
// tries it, may be others since. It pulls nothing again, also not a candidate that waits for its check while
// the registry says nothing.
func TestNoJobBeginsBeforeAnImageIsCheckedAgain(t *testing.T) {
	play(t, func(w *world) {
		w.first()
		w.checking(lasting(time.Hour))
		w.restart(ofJava)
		w.wait(59 * time.Minute)
		w.gives("java", "")
		w.wait(2 * time.Minute)
		w.gives("java", "first")
		w.publish(java, "second")
		w.wait(90 * time.Minute)
		w.engine.Break(enginetest.Digest, enginetest.Always(engine.ErrNotFound))
		w.restart(ofJava)
		w.wait(61 * time.Minute)
		w.gives("java", "first")
		w.wait(time.Hour)
		w.gives("java", "second")
		w.checkedWere("first for java", "first for java", "second for java", "first for java", "second for java")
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
		w.serve(ofJava)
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
		const moves = "registry.test/moves:1"
		w.publish(moves, "first")
		profiles := []Profile{ofJava, {Name: "node", Image: node}, {Name: "moves", Image: moves}}
		w.checking(func(_ context.Context, image string) (string, error) {
			if image == "java" {
				return "", errNoNetwork
			}
			return version, nil
		})
		w.serve(profiles...)
		w.publish(moves, "second")
		pulls := w.engine.Break(enginetest.Pull, enginetest.Always(errors.New("denied")))
		w.wait(90 * time.Minute)
		mend := w.engine.Break(enginetest.Digest, enginetest.Always(errors.New("503 from the registry")))
		w.wait(time.Hour)
		said := []string{"java candidate image_unchecked", "node current registry_failing", "first current registry_failing", "second candidate registry_failing"}
		w.has(said...)
		mend()
		pulls()
		mend = w.engine.Break(enginetest.Digest, enginetest.Never())
		w.checking(lasting(time.Hour))
		w.restart(profiles...)
		w.wait(50 * time.Second)
		w.has(said...)
		if why := w.keeper.Missing("java"); why.Code != "image_unchecked" || !strings.Contains(why.Message, "no network") {
			w.Errorf("it says %+v", why)
		}
		mend()
		w.wait(3 * time.Hour)
		w.has("java current", "node current", "first previous", "second current")
	})
}

// TestAReasonThatTheBookChanges is written once: what it gives back is shorter, and has another rune in
// the place of a broken one.
func TestAReasonThatTheBookChanges(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		steps := cut{}.at(w, 0)
		w.checking(refusing(errors.New("it said \xff and " + strings.Repeat("a", 2000))))
		w.serve(ofJava)
		w.wait(25 * time.Second)
		if n := steps(); n != 5 { // the question, the row, the pull, the check and what it said
			w.Errorf("it took %d steps", n)
		}
	})
}

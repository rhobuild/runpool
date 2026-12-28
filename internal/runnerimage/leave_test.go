// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
)

// TestAnImageLeavesAfterItsLastRunner: the engine keeps one that a container has, and before that
// one is made only the row of the runner tells.
func TestAnImageLeavesAfterItsLastRunner(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		first, _ := w.keeper.Of("java")
		ends := w.begins(first)
		w.publish(java, "second")
		w.wait(time.Hour)
		w.finishes("second")
		w.wait(time.Hour)
		w.has("first retiring", "second current")
		w.machine("first", "second")
		ends()
		w.wait(2 * time.Minute)
		w.has("second current")
		w.machine("second")
	})
}

// TestAnImageLeavesEachTime that its tag leaves it, also when it had come back.
func TestAnImageLeavesEachTime(t *testing.T) {
	play(t, func(w *world) {
		first := w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		moves := func(called string) {
			w.wait(time.Hour)
			w.gives("java", called)
			w.finishes(called)
			w.wait(3 * time.Minute)
			w.has(called + " current")
			w.machine(called)
		}
		w.publish(java, "second")
		moves("second")
		w.engine.Retag(java, first)
		moves("first")
		w.publish(java, "third")
		moves("third")
	})
}

// TestWhatIsOfSomebodyElseStays: an image that the machine had before, and one that somebody gave
// a tag since.
func TestWhatIsOfSomebodyElseStays(t *testing.T) {
	play(t, func(w *world) {
		first := w.publish(java, "first")
		_, err := w.engine.Pull(w.Context(), first, arch, nil)
		w.must(err)
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		second := w.publish(java, "second")
		w.wait(time.Hour)
		w.finishes("second")
		w.named.Store(second, []string{"mine:1"})
		w.publish(java, "third")
		w.wait(time.Hour)
		w.finishes("third")
		w.wait(5 * time.Minute)
		w.has("third current")
		w.machine("first", "second", "third")
		if n := w.engine.Calls(enginetest.RemoveImage); n != 0 {
			w.Errorf("it removed %d images", n)
		}
	})
}

// TestAnImageThatTheEngineKeepsIsRemovedLater, and is told once.
func TestAnImageThatTheEngineKeepsIsRemovedLater(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		w.wait(time.Hour)
		w.finishes("second")
		mend := w.engine.Break(enginetest.RemoveImage, enginetest.Always(errors.New("a container uses it")))
		w.wait(5 * time.Hour)
		w.has("first retiring", "second current")
		if n := w.logged("a container uses it"); n != 1 {
			w.Errorf("it was told %d times", n)
		}
		mend()
		w.wait(time.Hour)
		w.has("second current")
		w.machine("second")
	})
}

// TestARemovalThatHangs is left after some time, and is tried again.
func TestARemovalThatHangs(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		w.wait(time.Hour)
		w.finishes("second")
		mend := w.engine.Break(enginetest.RemoveImage, enginetest.Never())
		w.wait(20 * time.Minute)
		if n := w.logged("10m0s"); n != 1 {
			w.Errorf("it was told %d times", n)
		}
		mend()
		w.wait(20 * time.Minute)
		w.has("second current")
		w.machine("second")
	})
}

// TestOneDigestOfTwoReferences is one image of the machine, which stays while one of them has it.
func TestOneDigestOfTwoReferences(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "java")
		w.engine.Retag("registry.test/ci-java:lts", pinned)
		old, lts := Profile{Name: "old", Image: java}, Profile{Name: "lts", Image: "registry.test/ci-java:lts"}
		w.serve(old, lts)
		w.wait(time.Minute)
		w.has("java current", "java current")
		w.restart(lts)
		w.wait(3 * time.Minute)
		w.has("java current")
		w.machine("java")
		w.gives("lts", "java")
		if n := w.engine.Calls(enginetest.RemoveImage); n != 0 {
			w.Errorf("the image that serves was removed %d times", n)
		}
		w.restart()
		w.wait(3 * time.Minute)
		w.has()
		w.machine()
	})
}

// TestARunnerByOneNameKeepsTheImageOfAnother, since it is one image of the machine.
func TestARunnerByOneNameKeepsTheImageOfAnother(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "java")
		w.engine.Retag("registry.test/ci-java:lts", pinned)
		w.serve(Profile{Name: "old", Image: java}, Profile{Name: "lts", Image: "registry.test/ci-java:lts"})
		w.wait(time.Minute)
		lts, _ := w.keeper.Of("lts")
		ends := w.begins(lts)
		w.restart()
		w.wait(time.Hour)
		w.has("java retiring", "java retiring")
		w.machine("java")
		if n := w.engine.Calls(enginetest.RemoveImage); n != 0 {
			w.Errorf("it was removed %d times", n)
		}
		ends()
		w.wait(5 * time.Minute)
		w.has()
		w.machine()
	})
}

// TestAnImageThatIsNamedAgainWhileItIsRemoved is had again once that has ended, by whichever
// reference: only then is it known what is here.
func TestAnImageThatIsNamedAgainWhileItIsRemoved(t *testing.T) {
	const lts = "registry.test/ci-java:lts"
	for tag, before := range map[string]string{java: "second", lts: "other"} {
		t.Run(tag, func(t *testing.T) {
			play(t, func(w *world) {
				first := w.publish(java, "first")
				w.publish(lts, "other")
				w.serve(Profile{Name: java, Image: java}, Profile{Name: lts, Image: lts})
				w.wait(30 * time.Minute)
				w.publish(java, "second")
				w.wait(88 * time.Minute)
				w.finishes("second")
				w.asking(slow(enginetest.RemoveImage, 5*time.Minute))
				w.engine.Retag(tag, first)
				w.wait(4 * time.Minute) // the tags were asked after two hours
				w.gives(tag, before)
				if n := w.engine.Calls(enginetest.RemoveImage); n != 0 {
					w.Fatalf("it is removed already, %d times", n)
				}
				w.wait(5 * time.Minute)
				w.gives(tag, "first")
				w.machine("first", "second", "other")
				if n := w.engine.Calls(enginetest.RemoveImage); n != 1 {
					w.Errorf("it was removed %d times", n)
				}
			})
		})
	}
}

// TestAnImageOfSomebodyThatIsGone was his, and what Runpool pulled in its place leaves as any
// other that it pulled.
func TestAnImageOfSomebodyThatIsGone(t *testing.T) {
	play(t, func(w *world) {
		first := w.publish(java, "first")
		_, err := w.engine.Pull(w.Context(), first, arch, nil)
		w.must(err)
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		if !w.row("first").Preexisting {
			w.Error("it is taken for one of Runpool while it is here")
		}
		w.prune(first)
		w.wait(2 * time.Minute)
		w.gives("java", "first")
		w.publish(java, "second")
		w.wait(time.Hour)
		w.finishes("second")
		w.wait(5 * time.Minute)
		w.has("second current")
		w.machine("second")
	})
}

// TestAnImageForAnotherArchitectureIsSomebodys: it has the name of the one that is wanted, which
// comes beside it, and neither is removed.
func TestAnImageForAnotherArchitectureIsSomebodys(t *testing.T) {
	play(t, func(w *world) {
		first := w.publish(java, "first")
		_, err := w.engine.Pull(w.Context(), first, arch, nil)
		w.must(err)
		w.foreign.Store(first, true)
		w.asking(slow(enginetest.Pull, 5*time.Minute))
		w.serve(Profile{Name: "java", Image: java})
		w.wait(3 * time.Minute)
		w.gives("java", "")
		w.wait(7 * time.Minute)
		w.gives("java", "first")
		if !w.row("first").Preexisting {
			w.Error("it is taken for one of Runpool")
		}
	})
}

// TestWhoseAnImageIsWaitsForTheEngine: an error does not say that it was not there.
func TestWhoseAnImageIsWaitsForTheEngine(t *testing.T) {
	play(t, func(w *world) {
		first := w.publish(java, "first")
		_, err := w.engine.Pull(w.Context(), first, arch, nil)
		w.must(err)
		mend := w.engine.Break(enginetest.Image, enginetest.Always(errors.New("500")))
		w.serve(Profile{Name: "java", Image: java})
		w.wait(10 * time.Minute)
		w.has()
		mend()
		w.wait(10 * time.Minute)
		w.gives("java", "first")
		w.restart()
		w.wait(time.Hour)
		w.has()
		w.machine("first")
	})
}

// TestAPullThatTheEngineGoesOnWith, though the controller that asked for it has ended, leaves
// nothing on the machine when no profile names its image any more.
func TestAPullThatTheEngineGoesOnWith(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "java")
		w.publish(node, "node")
		w.asking(func(ctx context.Context, call enginetest.Call, name string) error {
			if call != enginetest.Pull || name != pinned {
				return nil
			}
			<-ctx.Done()
			go func() {
				if after(w.Context(), 20*time.Second) == nil {
					_, err := w.engine.Pull(w.Context(), pinned, arch, nil)
					w.must(err)
				}
			}()
			return ctx.Err()
		})
		w.serve(Profile{Name: "node", Image: node}, Profile{Name: "java", Image: java})
		w.wait(10 * time.Minute)
		w.has("node current", "java candidate")
		w.restart(Profile{Name: "node", Image: node})
		w.wait(30 * time.Second)
		w.has("node current", "java retiring")
		w.machine("node", "java")
		w.wait(3 * time.Minute)
		w.has("node current")
		w.machine("node")
		w.gives("java", "")
	})
}

// stubborn is a book that retires nothing.
type stubborn struct{ *book }

func (stubborn) RetireImages(context.Context, string) error { return errors.New("the book refuses") }

// TestWhatCannotLeaveStopsNoOther: the book refuses to retire what no profile names any more.
func TestWhatCannotLeaveStopsNoOther(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "java")
		w.publish(node, "node")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.parts.Book = stubborn{w.book}
		w.restart(Profile{Name: "node", Image: node})
		w.wait(time.Minute)
		w.gives("node", "node")
		if all := w.passed(); all[len(all)-1] == nil {
			w.Error("the pass does not tell of it")
		}
	})
}

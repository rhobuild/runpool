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
		w.first()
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

// TestWhatIsOfSomebodyElseStays: an image that the machine had before, though for another architecture,
// and one that somebody gave a tag since.
func TestWhatIsOfSomebodyElseStays(t *testing.T) {
	play(t, func(w *world) {
		first := w.publish(java, "first")
		_, err := w.engine.Pull(w.Context(), first, arch, nil)
		w.must(err)
		w.foreign.Store(first, true)
		w.serve(ofJava)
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

// TestAnImageThatTheEngineKeepsIsRemovedLater, and is told once. A removal that hangs is left after
// some time.
func TestAnImageThatTheEngineKeepsIsRemovedLater(t *testing.T) {
	for says, keeps := range map[string]enginetest.Fault{"a container uses it": enginetest.Always(errors.New("a container uses it")), "10m0s": enginetest.Never()} {
		t.Run(says, func(t *testing.T) {
			play(t, func(w *world) {
				w.second()
				w.finishes("second")
				mend := w.engine.Break(enginetest.RemoveImage, keeps)
				w.wait(5 * time.Hour)
				w.has("first retiring", "second current")
				if n := w.logged(says); n != 1 {
					w.Errorf("it was told %d times", n)
				}
				mend()
				w.wait(time.Hour + 10*time.Minute)
				w.has("second current")
				w.machine("second")
			})
		})
	}
}

// TestOneDigestOfTwoReferences is one image of the machine, which stays while a profile has it by one
// of them, and then while a runner does. One that failed by the first is checked by the second too.
func TestOneDigestOfTwoReferences(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "java")
		w.engine.Retag("registry.test/ci-java:lts", pinned)
		lts := Profile{Name: "lts", Image: "registry.test/ci-java:lts"}
		w.checking(refusing(errNoDocker))
		w.serve(ofJava)
		w.wait(time.Minute)
		w.restart(ofJava, lts)
		w.wait(time.Minute)
		w.has("java failed image_refused", "java failed image_refused")
		w.checking(lasting(0))
		w.restart(ofJava, lts)
		w.wait(time.Minute)
		w.has("java current", "java current")
		w.restart(lts)
		w.wait(3 * time.Minute)
		w.has("java current")
		w.gives("lts", "java")
		of, _ := w.keeper.Of("lts")
		w.restart(ofJava, lts)
		w.wait(time.Minute)
		ends := w.begins(of)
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

// TestAnImageThatIsNamedAgainWhileItIsRemoved is had again once that has ended, also by another
// reference: only then is it known what is here.
func TestAnImageThatIsNamedAgainWhileItIsRemoved(t *testing.T) {
	const lts = "registry.test/ci-java:lts"
	play(t, func(w *world) {
		first := w.publish(java, "first")
		w.publish(lts, "other")
		w.serve(ofJava, Profile{Name: "lts", Image: lts})
		w.wait(30 * time.Minute)
		w.publish(java, "second")
		w.wait(88 * time.Minute)
		w.finishes("second")
		w.asking(slow(enginetest.RemoveImage, 5*time.Minute))
		w.engine.Retag(lts, first)
		w.wait(4 * time.Minute) // the tags were asked after two hours
		w.gives("lts", "other")
		if n := w.engine.Calls(enginetest.RemoveImage); n != 0 {
			w.Fatalf("it is removed already, %d times", n)
		}
		w.wait(5 * time.Minute)
		w.gives("lts", "first")
		w.machine("first", "second", "other")
	})
}

// TestAnImageOfSomebodyThatIsGone was his, and what Runpool pulled in its place leaves as any
// other that it pulled.
func TestAnImageOfSomebodyThatIsGone(t *testing.T) {
	play(t, func(w *world) {
		first := w.publish(java, "first")
		_, err := w.engine.Pull(w.Context(), first, arch, nil)
		w.must(err)
		w.serve(ofJava)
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

// TestWhoseAnImageIsWaitsForTheEngine: an error does not say that it was not there.
func TestWhoseAnImageIsWaitsForTheEngine(t *testing.T) {
	play(t, func(w *world) {
		first := w.publish(java, "first")
		_, err := w.engine.Pull(w.Context(), first, arch, nil)
		w.must(err)
		mend := w.engine.Break(enginetest.Image, enginetest.Always(errors.New("500")))
		w.serve(ofJava)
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
		w.serve(Profile{Name: "node", Image: node}, ofJava)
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

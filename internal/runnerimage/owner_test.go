// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
)

// TestTheNameOfAnImageThatLeavesIsSomebodys: he pulled the same digest for another architecture, so what
// has the name by then is his.
func TestTheNameOfAnImageThatLeavesIsSomebodys(t *testing.T) {
	play(t, func(w *world) {
		first, _ := w.second()
		w.foreign.Store(first, true)
		w.finishes("second")
		w.wait(5 * time.Minute)
		w.has("second current")
		if n := w.engine.Calls(enginetest.RemoveImage); n != 0 {
			w.Errorf("it removed %d images", n)
		}
	})
}

// TestAnotherTagOfAnImageThatIsHere is of whoever pulled it, since the machine has it by one name.
func TestAnotherTagOfAnImageThatIsHere(t *testing.T) {
	for name, his := range map[string]bool{"somebody pulled it": true, "Runpool pulled it": false} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				const lts = "registry.test/ci-java:lts"
				pinned := w.publish(java, "java")
				w.engine.Retag(lts, pinned)
				if his {
					_, err := w.engine.Pull(w.Context(), pinned, arch, nil)
					w.must(err)
				}
				w.serve(Profile{Name: "one", Image: java})
				w.wait(time.Minute)
				w.restart(Profile{Name: "one", Image: java}, Profile{Name: "two", Image: lts})
				w.wait(time.Minute)
				w.gives("two", "java")
				w.restart(Profile{Name: "two", Image: lts})
				w.wait(5 * time.Minute)
				w.has("java current")
				w.restart()
				w.wait(5 * time.Minute)
				w.has()
				if his {
					w.machine("java")
				} else {
					w.machine()
				}
			})
		})
	}
}

// TestTheNameOfAnotherRegistryIsSomebodys, who pulled by it what Runpool has by its own.
func TestTheNameOfAnotherRegistryIsSomebodys(t *testing.T) {
	play(t, func(w *world) {
		w.parts.Engine = mirrored{asked{w}}
		first := w.first()
		w.restart(ofJava, Profile{Name: "his", Image: strings.Replace(first, "registry.test", "mirror.test", 1)})
		w.wait(time.Minute)
		w.gives("his", "first")
		w.restart(ofJava)
		w.wait(5 * time.Minute)
		w.has("first current")
		if n := w.engine.Calls(enginetest.RemoveImage); n != 0 {
			w.Errorf("it removed %d images", n)
		}
	})
}

// mirrored is an engine that has each image by the name of a second registry too.
type mirrored struct{ asked }

func (m mirrored) Image(ctx context.Context, name string) (engine.Image, error) {
	return m.asked.Image(ctx, strings.Replace(name, "mirror.test", "registry.test", 1))
}

// TestAnImageThatNeverServedLeaves, though it is for another architecture: Runpool pulled it.
func TestAnImageThatNeverServedLeaves(t *testing.T) {
	play(t, func(w *world) {
		other := w.publish(java, "other")
		w.asking(func(ctx context.Context, call enginetest.Call, name string) error {
			if call != enginetest.Pull || name != other {
				return nil
			}
			if _, err := w.engine.Pull(ctx, name, arch, nil); err != nil {
				return err
			}
			w.foreign.Store(name, true) // Docker tells which architecture it is for once it has it
			return engine.ErrOtherArchitecture
		})
		w.serve(ofJava)
		w.wait(time.Minute)
		w.has("other failed image_refused")
		w.machine("other")
		w.publish(java, "java")
		w.wait(time.Hour + 5*time.Minute)
		w.has("java current")
		w.machine("java")
	})
}

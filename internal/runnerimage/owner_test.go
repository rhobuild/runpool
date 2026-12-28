// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"context"
	"strings"
	"sync/atomic"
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
		first := w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		w.wait(time.Hour)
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
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.has("other failed image_refused")
		w.machine("other")
		w.publish(java, "java")
		w.wait(time.Hour + 5*time.Minute)
		w.has("java current")
		w.machine("java")
	})
}

// TestOneDigestOfTwoRegistries is Runpool's by the name that it pulled it by, and somebody's by the
// one that he did.
func TestOneDigestOfTwoRegistries(t *testing.T) {
	for name, his := range map[string]bool{"somebody pulled it by the second": true, "nobody did": false} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				m := &mirror{asked: asked{w}, digest: digestOf(w.publish(java, "java"))}
				m.here.Store(his)
				w.parts.Engine = m
				w.serve(Profile{Name: "one", Image: java})
				w.wait(time.Minute)
				w.restart(Profile{Name: "one", Image: "mirror.test/ci-java:21"})
				w.wait(3 * time.Minute)
				w.gives("one", "java")
				w.restart()
				w.wait(3 * time.Minute)
				w.has()
				if m.here.Load() != his {
					w.Errorf("the machine has it by the second name: %t", !his)
				}
			})
		})
	}
}

// mirror is an engine whose second registry has the image of the first one.
type mirror struct {
	asked
	digest string
	here   atomic.Bool // by the name of the second registry
}

func (m *mirror) Digest(ctx context.Context, tag string, login *engine.Login) (string, error) {
	if strings.HasPrefix(tag, "mirror.test/") {
		return m.digest, nil
	}
	return m.asked.Digest(ctx, tag, login)
}

func (m *mirror) Image(ctx context.Context, name string) (engine.Image, error) {
	if !strings.HasPrefix(name, "mirror.test/") {
		return m.asked.Image(ctx, name)
	}
	if !m.here.Load() {
		return engine.Image{}, engine.ErrNotFound
	}
	return engine.Image{Digest: m.digest, Architecture: arch}, nil
}

func (m *mirror) Pull(ctx context.Context, name, architecture string, login *engine.Login) (engine.Image, error) {
	if !strings.HasPrefix(name, "mirror.test/") {
		return m.asked.Pull(ctx, name, architecture, login)
	}
	m.here.Store(true)
	return m.Image(ctx, name)
}

func (m *mirror) RemoveImage(ctx context.Context, name string) error {
	if !strings.HasPrefix(name, "mirror.test/") {
		return m.asked.RemoveImage(ctx, name)
	}
	m.here.Store(false)
	return nil
}

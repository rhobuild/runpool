// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
)

// TestAWrongImageStopsNoOther, nor the passes that say that the controller lives: one that no
// registry has, one whose registry gives no answer, one whose pull hangs and one that does not serve.
func TestAWrongImageStopsNoOther(t *testing.T) {
	play(t, func(w *world) {
		w.publish("registry.test/hangs:1", "hangs")
		w.publish("registry.test/silent:1", "silent")
		w.publish("registry.test/unfit:1", "unfit")
		w.publish(node, "node")
		w.asking(func(ctx context.Context, call enginetest.Call, name string) error {
			if call == enginetest.Pull && strings.Contains(name, "hangs") || call == enginetest.Digest && strings.Contains(name, "silent") {
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		})
		w.checking(func(_ context.Context, image string) (string, error) {
			if image == "unfit" {
				return "", errNoDocker
			}
			return version, nil
		})
		w.serve(Profile{Name: "none", Image: "registry.test/none:1"}, Profile{Name: "hangs", Image: "registry.test/hangs:1"},
			Profile{Name: "silent", Image: "registry.test/silent:1"}, Profile{Name: "unfit", Image: "registry.test/unfit:1"},
			Profile{Name: "node", Image: node})
		w.gives("node", "node")
		w.wait(3 * time.Hour)
		w.has("hangs candidate image_missing", "unfit failed image_refused", "node current")
		for _, profile := range []string{"none", "silent"} {
			if why := w.keeper.Missing(profile); why.Code != "image_missing" || !strings.Contains(why.Message, "registry.test") {
				w.Errorf("%s has no image, and it says %+v", profile, why)
			}
		}
		if why := w.keeper.Missing("hangs"); !strings.Contains(why.Message, "2h0m0s") {
			w.Errorf("a pull that hangs says %+v", why)
		}
		if n := len(w.passed()); n < 3*60 {
			w.Errorf("there were %d passes in three hours", n)
		}
		for _, err := range w.passed() {
			if err != nil {
				w.Fatalf("a pass failed on this machine: %v", err)
			}
		}
	})
}

func TestAnImageThatSomebodyPrunedComesAgain(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.asking(slow(enginetest.Pull, 5*time.Minute))
		w.prune(pinned)
		w.wait(time.Minute)
		w.gives("java", "")
		w.has("first current")
		w.wait(6 * time.Minute)
		w.gives("java", "first")
		w.checkedWere("first for java")
		// A registry that has it no more leaves it missing, and says so.
		mend := w.engine.Break(enginetest.Pull, enginetest.Always(errors.New("denied")))
		w.prune(pinned)
		w.wait(10 * time.Minute)
		w.has("first current image_missing")
		w.gives("java", "")
		if why := w.keeper.Missing("java"); why.Code != "image_missing" || !strings.Contains(why.Message, "denied") {
			w.Errorf("it says %+v", why)
		}
		mend()
		w.wait(20 * time.Minute)
		w.has("first current")
		w.gives("java", "first")
	})
}

// TestSomebodyBringsWhatWasMissing: what was wrong ends with it, and is said no more.
func TestSomebodyBringsWhatWasMissing(t *testing.T) {
	for code, low := range map[string]bool{"image_missing": false, "disk_low": true} {
		t.Run(code, func(t *testing.T) {
			play(t, func(w *world) {
				first := w.publish(java, "first")
				w.serve(Profile{Name: "java", Image: java})
				w.wait(time.Minute)
				w.asking(func(_ context.Context, call enginetest.Call, _ string) error {
					if call == enginetest.Pull {
						return errors.New("denied")
					}
					return nil
				})
				w.lower(low)
				w.prune(first)
				w.wait(20 * time.Minute)
				w.has("first current " + code)
				_, err := w.engine.Pull(w.Context(), first, arch, nil)
				w.must(err)
				w.wait(time.Minute)
				w.gives("java", "first")
				w.has("first current")
				// The next time it is as if nothing had failed before.
				w.lower(false)
				w.asking(func(context.Context, enginetest.Call, string) error { return nil })
				w.prune(first)
				w.wait(time.Minute)
				w.gives("java", "first")
			})
		})
	}
}

// TestNothingIsPulledWhileTheDiskIsLow, a pull that goes on ends, and the image in force serves.
func TestNothingIsPulledWhileTheDiskIsLow(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java}, Profile{Name: "node", Image: node})
		w.wait(time.Minute)
		w.lower(true)
		w.publish(java, "second")
		w.wait(2 * time.Hour)
		w.has("first current", "second candidate disk_low")
		w.gives("java", "first")
		w.publish(java, "third") // which the tag is asked for all the same
		w.wait(time.Hour + 3*time.Minute)
		w.has("first current", "third candidate disk_low")
		if n := w.engine.Calls(enginetest.Pull); n != 1 {
			w.Errorf("it pulled %d times", n)
		}
		w.lower(false)
		w.asking(slow(enginetest.Pull, 30*time.Minute))
		w.wait(time.Minute)
		w.has("first current", "third candidate")
		w.lower(true)
		w.wait(time.Minute)
		w.has("first current", "third candidate disk_low")
		w.machine("first")
		w.lower(false)
		w.wait(time.Hour + 33*time.Minute)
		w.gives("java", "third")
		if n := w.logged("disk_low"); n != 3 { // of the second image, of the third, and of its pull
			w.Errorf("the disk was told %d times", n)
		}
	})
}

// TestADiskThatEachPullFills: one that is ended is begun again after waits that grow, up to a day,
// since it takes the same room each time. The tag is asked all the same, and what it has by then
// is what is pulled.
func TestADiskThatEachPullFills(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		var begun []time.Duration
		start := time.Now()
		w.asking(func(ctx context.Context, call enginetest.Call, _ string) error {
			if call != enginetest.Pull {
				return nil
			}
			begun = append(begun, time.Since(start).Round(time.Hour))
			if err := after(ctx, 4*time.Minute); err != nil {
				return err
			}
			w.lower(true)
			<-ctx.Done()
			w.lower(false)
			return ctx.Err()
		})
		w.serve(Profile{Name: "java", Image: java})
		w.wait(75 * time.Hour)
		if want := []time.Duration{0, time.Hour, 3 * time.Hour, 7 * time.Hour, 15 * time.Hour, 31 * time.Hour, 55 * time.Hour}; !slices.Equal(begun, want) {
			w.Errorf("the pulls were begun after %v, want %v", begun, want)
		}
		w.has("first candidate disk_low")
		if why := w.keeper.Missing("java"); why.Code != "disk_low" || !strings.Contains(why.Message, "24h0m0s") {
			w.Errorf("between two pulls it says %+v", why)
		}
		w.asking(func(context.Context, enginetest.Call, string) error { return nil })
		w.publish(java, "second")
		w.wait(time.Hour + time.Minute)
		w.gives("java", "second")
	})
}

// TestADiskThatFillsAnew has the first wait again: the image was here meanwhile, or its tag had
// another one.
func TestADiskThatFillsAnew(t *testing.T) {
	for name, between := range map[string]func(w *world, first, second string){
		"it was here": func(w *world, _, second string) {
			w.asking(func(context.Context, enginetest.Call, string) error { return nil })
			w.wait(4 * time.Hour)
			w.gives("java", "second")
			w.prune(second)
		},
		"its tag had another": func(w *world, first, second string) {
			w.engine.Retag(java, first)
			w.wait(time.Hour)
			w.has("first current")
			w.engine.Retag(java, second)
			w.wait(time.Hour)
		},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				first := w.publish(java, "first")
				w.serve(Profile{Name: "java", Image: java})
				w.wait(time.Minute)
				var begun atomic.Int64
				fills := func(ctx context.Context, call enginetest.Call, _ string) error {
					if call != enginetest.Pull {
						return nil
					}
					begun.Add(1)
					w.lower(true)
					<-ctx.Done()
					w.lower(false)
					return ctx.Err()
				}
				w.asking(fills)
				second := w.publish(java, "second")
				w.wait(4*time.Hour + 10*time.Minute) // after an hour, two and four, so the next one is far
				if n := begun.Load(); n != 3 {
					w.Fatalf("%d pulls were begun", n)
				}
				begun.Store(0)
				between(w, first, second)
				w.asking(fills)
				w.wait(70 * time.Minute)
				if n := begun.Load(); n != 2 { // at once, and after an hour
					w.Errorf("then %d pulls were begun", n)
				}
			})
		})
	}
}

// TestADiskThatWasLowBeforeAPull has it begun as soon as there is room.
func TestADiskThatWasLowBeforeAPull(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.lower(true)
		w.serve(Profile{Name: "java", Image: java})
		w.wait(5 * time.Hour)
		if why := w.keeper.Missing("java"); why.Code != "disk_low" {
			w.Errorf("it says %+v", why)
		}
		w.lower(false)
		w.wait(time.Minute)
		w.gives("java", "first")
		w.has("first current")
	})
}

// TestAPullThatEndsWellWithNoImage is one that failed, and is not begun again at once.
func TestAPullThatEndsWellWithNoImage(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "first")
		w.parts.Engine = forgetful{asked{w}, func() { w.prune(pinned) }}
		w.serve(Profile{Name: "java", Image: java})
		w.wait(10 * time.Minute)
		w.has("first candidate image_missing")
		if n := w.engine.Calls(enginetest.Pull); n > 6 {
			w.Errorf("it pulled %d times in ten minutes", n)
		}
	})
}

// forgetful is an engine that loses what it pulled before it says so.
type forgetful struct {
	asked
	lose func()
}

func (f forgetful) Pull(ctx context.Context, name, architecture string, login *engine.Login) (engine.Image, error) {
	found, err := f.asked.Pull(ctx, name, architecture, login)
	f.lose()
	return found, err
}

// TestAnImageForAnotherArchitecture is refused when that is what the registry gives.
func TestAnImageForAnotherArchitecture(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.engine.Publish(java, engine.Image{Architecture: "amd64"}, nil, nil)
		w.calls(pinned, "other")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(3 * time.Hour)
		w.has("other failed image_refused")
		w.gives("java", "")
		if why := w.keeper.Missing("java"); why.Code != "image_refused" || !strings.Contains(why.Message, "amd64") {
			w.Errorf("it says %+v", why)
		}
		if n := w.engine.Calls(enginetest.Pull); n != 1 {
			w.Errorf("it pulled %d times", n)
		}
		w.checkedWere()
	})
}

// TestAnotherArchitectureInItsPlace: somebody pulled the digest of an index for another one, so
// what the machine has by that name serves nobody until the right one is there again.
func TestAnotherArchitectureInItsPlace(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.asking(slow(enginetest.Pull, 5*time.Minute))
		w.foreign.Store(pinned, true)
		w.wait(time.Minute)
		w.gives("java", "")
		image := Image{Reference: java, Digest: digestOf(pinned)}
		if found, err := w.keeper.Find(w.Context(), image); !errors.Is(err, engine.ErrNotFound) {
			w.Errorf("a runner found %+v, %v", found, err)
		}
		w.wait(6 * time.Minute)
		w.gives("java", "first")
		w.has("first current")
		w.engine.Break(enginetest.Pull, enginetest.Always(engine.ErrOtherArchitecture))
		w.foreign.Store(pinned, true)
		before := w.engine.Calls(enginetest.Pull)
		w.wait(time.Hour)
		w.has("first current image_missing")
		if n := w.engine.Calls(enginetest.Pull) - before; n < 4 || n > 7 {
			w.Errorf("it was pulled %d times in an hour", n)
		}
	})
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
)

func TestAnImageServesOnceItPassedItsCheck(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "first")
		w.checking(func(ctx context.Context, _ string) (string, error) { return version, after(ctx, time.Hour) })
		w.serve(Profile{Name: "java", Image: java})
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

// TestTheFormerImageServesWhileTheNextIsChecked, and while it is pulled.
func TestTheFormerImageServesWhileTheNextIsChecked(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.publish(java, "second")
		w.asking(slow(enginetest.Pull, 20*time.Minute))
		w.checking(func(ctx context.Context, _ string) (string, error) { return version, after(ctx, 20*time.Minute) })
		w.wait(time.Hour + 38*time.Minute)
		w.has("first current", "second candidate")
		w.gives("java", "first")
		w.wait(3 * time.Minute)
		w.has("first previous", "second current")
		w.gives("java", "second")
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
		w.restart(Profile{Name: "java", Image: java})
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
		w.checking(func(ctx context.Context, _ string) (string, error) { return "2.340.0", after(ctx, time.Hour) })
		w.restart(Profile{Name: "small"})
		w.gives("small", "first")
		w.has("first current", "second candidate")
		w.wait(time.Hour)
		w.gives("small", "second")
	})
}

// TestAnotherImageForAProfile leaves it with none until that one passed, and the one of before
// leaves the machine.
func TestAnotherImageForAProfile(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "java")
		w.publish(node, "node")
		w.serve(Profile{Name: "one", Image: java})
		w.wait(time.Minute)
		w.gives("one", "java")
		w.checking(func(ctx context.Context, _ string) (string, error) { return version, after(ctx, 10*time.Minute) })
		w.restart(Profile{Name: "one", Image: node})
		w.wait(9 * time.Minute)
		w.gives("one", "")
		w.wait(2 * time.Minute)
		w.gives("one", "node")
		w.has("node current")
		w.machine("node")
		// Nothing says any more that the first one passed.
		w.restart(Profile{Name: "one", Image: java})
		w.wait(9 * time.Minute)
		w.gives("one", "")
		w.wait(2 * time.Minute)
		w.gives("one", "java")
		w.checkedWere("java for one", "node for one", "java for one")
	})
}

// TestADigestThatPassedServesByEachName: the file pins the image that its tag has already. The
// bytes are the same, so nothing is to be checked again, and the profile has no moment with none.
func TestADigestThatPassedServesByEachName(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "java")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.checking(func(ctx context.Context, _ string) (string, error) { return version, after(ctx, 5*time.Hour) })
		w.restart(Profile{Name: "java", Image: java + "@" + digestOf(pinned)})
		w.gives("java", "java")
		if got, _ := w.keeper.Of("java"); got.RunnerVersion != version {
			w.Errorf("its runner is %q", got.RunnerVersion)
		}
		w.wait(time.Hour)
		w.has("java current")
		w.checkedWere("java for java")
	})
}

// TestADigestThatFailedByOneNameIsCheckedByAnother, since its profiles are others.
func TestADigestThatFailedByOneNameIsCheckedByAnother(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "java")
		w.engine.Retag("registry.test/ci-java:lts", pinned)
		w.checking(func(context.Context, string) (string, error) { return "", errNoDocker })
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.checkingAs(func(_ context.Context, profile, _ string) (string, error) {
			if profile == "java" {
				return "", errNoDocker
			}
			return version, nil
		})
		w.restart(Profile{Name: "java", Image: java}, Profile{Name: "lts", Image: "registry.test/ci-java:lts"})
		w.gives("lts", "java")
		w.has("java failed image_refused", "java current")
		if java, lts := w.checkedTimes("java for java"), w.checkedTimes("java for lts"); java != 2 || lts != 1 {
			w.Errorf("it was checked %d times as java and %d as lts", java, lts)
		}
	})
}

// TestATagThatGoesBack finds the image of before with its check, while it is the way back.
func TestATagThatGoesBack(t *testing.T) {
	play(t, func(w *world) {
		first := w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.finishes("first")
		w.publish(java, "second")
		w.wait(time.Hour)
		w.has("first previous", "second current")
		w.engine.Retag(java, first)
		w.wait(time.Hour)
		w.gives("java", "first")
		w.checkedWere("first for java", "second for java")
		// The second one ran no job, so nothing goes back to it.
		w.wait(5 * time.Minute)
		w.has("first current")
		w.machine("first")
	})
}

// TestATagThatGoesBackLeavesTheOneThatFailed, or that never came: it has nothing left to say.
func TestATagThatGoesBackLeavesTheOneThatFailed(t *testing.T) {
	for name, wrong := range map[string]func(w *world) (second string){
		"it was refused": func(w *world) string {
			w.checking(func(context.Context, string) (string, error) { return "", errNoDocker })
			return "second failed image_refused"
		},
		"it never came": func(w *world) string {
			w.engine.Break(enginetest.Pull, enginetest.Always(engine.ErrNotFound))
			return "second candidate image_missing"
		},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				first := w.publish(java, "first")
				w.serve(Profile{Name: "java", Image: java})
				w.wait(time.Minute)
				second := wrong(w)
				w.publish(java, "second")
				w.wait(time.Hour)
				w.has("first current", second)
				w.engine.Retag(java, first)
				w.wait(time.Hour + 5*time.Minute)
				w.has("first current")
				w.machine("first")
			})
		})
	}
}

// TestATagThatMovesDuringACheck has what is checked in force first, and then goes on to the last one.
func TestATagThatMovesDuringACheck(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.checking(func(ctx context.Context, _ string) (string, error) { return version, after(ctx, 90*time.Minute) })
		w.publish(java, "second")
		w.wait(time.Hour)
		w.publish(java, "third")
		w.wait(30 * time.Minute)
		w.publish(java, "fourth")
		w.wait(61 * time.Minute)
		w.gives("java", "second")
		w.has("first previous", "second current", "fourth candidate")
		w.wait(90 * time.Minute)
		w.gives("java", "fourth")
		w.checkedWere("first for java", "second for java", "fourth for java")
	})
}

// TestATagThatMovesEachHourStillAdvances, though each of its images takes longer to be in force, and
// is had or checked at the second try alone.
func TestATagThatMovesEachHourStillAdvances(t *testing.T) {
	const long = 80*time.Minute + 30*time.Second
	for name, slowly := range map[string]func(w *world, second func(of string) bool){
		"a pull": func(w *world, _ func(string) bool) { w.asking(slow(enginetest.Pull, long)) },
		"a second pull": func(w *world, second func(string) bool) {
			w.asking(func(ctx context.Context, call enginetest.Call, name string) error {
				if call != enginetest.Pull {
					return nil
				}
				if !second(name) {
					return errors.New("the connection was lost")
				}
				return after(ctx, long)
			})
		},
		"a second check": func(w *world, second func(string) bool) {
			w.checking(func(ctx context.Context, image string) (string, error) {
				if !second(image) {
					return "", errors.New("no network could be made")
				}
				return version, after(ctx, long)
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				begun := map[string]bool{} // one at a time
				slowly(w, func(of string) bool { was := begun[of]; begun[of] = true; return was })
				w.publish(java, "0")
				w.serve(Profile{Name: "java", Image: java})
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

// TestATagThatMovedBetweenTwoControllers: the second one asks before it goes on with the image that
// the first one had begun to pull, however long its registry takes.
func TestATagThatMovedBetweenTwoControllers(t *testing.T) {
	play(t, func(w *world) {
		second := w.publish(java, "second")
		w.publish(node, "node")
		var pulled atomic.Int64
		w.asking(func(ctx context.Context, call enginetest.Call, name string) error {
			switch {
			case call == enginetest.Pull && name == second:
				pulled.Add(1)
				<-ctx.Done()
				return ctx.Err()
			case call == enginetest.Digest && name == java:
				return after(ctx, 30*time.Second)
			}
			return nil
		})
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		w.has("second candidate")
		w.publish(java, "third")
		w.restart(Profile{Name: "java", Image: java}, Profile{Name: "node", Image: node}) // whose steps have it pass meanwhile
		w.wait(time.Minute)
		w.gives("node", "node")
		w.gives("java", "third")
		if n := pulled.Load(); n != 1 {
			w.Errorf("the image that the tag has no more was pulled %d times", n)
		}
	})
}

// TestAnImageIsLookedForOnceInAPass, however many changes come of it: the engine may be slow to tell.
func TestAnImageIsLookedForOnceInAPass(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		var looks atomic.Int64
		w.asking(func(_ context.Context, call enginetest.Call, _ string) error {
			if call == enginetest.Image {
				looks.Add(1)
			}
			return nil
		})
		w.checking(func(context.Context, string) (string, error) { looks.Store(0); return version, nil })
		w.serve(Profile{Name: "java", Image: java})
		w.has("first current")
		if n := looks.Load(); n != 1 {
			w.Errorf("the pass that has it in force looks for it %d times", n)
		}
	})
}

// TestARunnerFindsItsImage as the machine has it, and has one that is gone brought at once.
func TestARunnerFindsItsImage(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Second)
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

// TestARunnerOfTheImageBefore does not find it any more, and the one in force stays.
func TestARunnerOfTheImageBefore(t *testing.T) {
	play(t, func(w *world) {
		first := w.publish(java, "first")
		w.serve(Profile{Name: "java", Image: java})
		w.wait(time.Minute)
		old, _ := w.keeper.Of("java")
		w.publish(java, "second")
		w.wait(time.Hour)
		w.prune(first)
		if _, err := w.keeper.Find(w.Context(), old); !errors.Is(err, engine.ErrNotFound) {
			w.Error(err)
		}
		w.gives("java", "second")
	})
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
)

// TestProfilesWithOneReferenceShareOneImage, which is pulled and checked once.
func TestProfilesWithOneReferenceShareOneImage(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.serve(Profile{Name: "small", Image: java}, Profile{Name: "large", Image: java})
		w.wait(time.Minute)
		w.gives("small", "first")
		w.gives("large", "first")
		w.checkedWere("first for small")
		if n := w.engine.Calls(enginetest.Pull); n != 1 {
			w.Errorf("it was pulled %d times", n)
		}
	})
}

// TestWhatOneProfileAsksStopsNoOther of the same image: no runner of the first one can begin, on
// this machine or on any, and the image passes as the second one. Only what is wrong with the
// image for the first one says that the image does not serve it.
func TestWhatOneProfileAsksStopsNoOther(t *testing.T) {
	for name, c := range map[string]struct {
		wrong error
		hangs bool
		code  string // for the first profile
	}{
		"its size never fits":        {errors.New("the machine has no 64 processors"), false, ""},
		"its daemon.json is refused": {errNoDocker, false, "image_refused"},
		"its check hangs":            {nil, true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				w.publish(java, "java")
				w.checkingAs(func(ctx context.Context, profile, _ string) (string, error) {
					if profile != "one" {
						return version, nil
					}
					if c.hangs {
						<-ctx.Done()
						return "", ctx.Err()
					}
					return "", c.wrong
				})
				w.serve(Profile{Name: "one", Image: java}, Profile{Name: "two", Image: java}, Profile{Name: "three", Image: java})
				w.wait(24*time.Hour + time.Second)
				w.has("java current")
				w.gives("two", "java")
				w.gives("three", "java")
				w.checkedWere("java for one", "java for two")
				if c.code == "" {
					w.gives("one", "java")
					return
				}
				w.gives("one", "")
				if why := w.keeper.Missing("one"); why.Code != c.code || !strings.Contains(why.Message, "dockerd") {
					w.Errorf("the first profile says %+v", why)
				}
				if n := w.logged("profile=one"); n != 1 {
					w.Errorf("it was told %d times", n)
				}
			})
		})
	}
}

// TestAnImageFailsOnceItFailedAsEachProfile, and says how it did as each one. While one of them
// could not tell, nothing is known of the image.
func TestAnImageFailsOnceItFailedAsEachProfile(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "java")
		var able atomic.Bool
		w.checkingAs(func(_ context.Context, profile, _ string) (string, error) {
			if profile == "two" && !able.Load() {
				return "", errors.New("no network could be made")
			}
			return "", fmt.Errorf("%w: no dockerd for %s", ErrUnfit, profile)
		})
		w.serve(Profile{Name: "one", Image: java}, Profile{Name: "two", Image: java})
		w.wait(time.Second)
		w.has("java candidate image_unchecked")
		able.Store(true)
		w.wait(time.Minute)
		w.has("java failed image_refused")
		for _, profile := range []string{"one", "two"} {
			why := w.keeper.Missing(profile)
			if why.Code != "image_refused" || !strings.Contains(why.Message, "no dockerd for one") || !strings.Contains(why.Message, "no dockerd for two") {
				w.Errorf("%s says %+v", profile, why)
			}
		}
	})
}

// TestAnImageThatServesTheProfile takes the place of one that did not, and it has one again.
func TestAnImageThatServesTheProfile(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		w.checkingAs(func(_ context.Context, profile, image string) (string, error) {
			if profile == "one" && image == "first" {
				return "", errNoDocker
			}
			return version, nil
		})
		w.serve(Profile{Name: "one", Image: java}, Profile{Name: "two", Image: java})
		w.wait(time.Minute)
		w.gives("one", "")
		w.gives("two", "first")
		w.publish(java, "second")
		w.wait(time.Hour)
		w.gives("one", "second")
		w.gives("two", "second")
	})
}

// TestAnImageThatPassedByAnotherName says no more that nobody could check it by this one, and the check
// that goes on by this one is left.
func TestAnImageThatPassedByAnotherName(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "java")
		const lts = "registry.test/ci-java:lts"
		w.engine.Retag(lts, pinned)
		var tried, ended atomic.Bool
		w.checkingAs(func(ctx context.Context, profile, _ string) (string, error) {
			if profile == "java" {
				if tried.Swap(true) {
					<-ctx.Done()
					ended.Store(true)
				}
				return "", errors.New("the machine has no 64 processors")
			}
			return version, after(ctx, 10*time.Minute)
		})
		w.serve(Profile{Name: "java", Image: java}, Profile{Name: "lts", Image: lts})
		w.wait(9 * time.Minute)
		w.has("java candidate image_unchecked", "java candidate")
		w.wait(3 * time.Minute)
		w.gives("java", "java")
		w.has("java current", "java current")
		if n := w.logged("image_unchecked"); !ended.Load() || n != 1 {
			w.Errorf("the check ended: %t, and it was told %d times", ended.Load(), n)
		}
	})
}

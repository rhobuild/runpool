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

	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
)

// TestWhatOneProfileAsksStopsNoOther of the same image: no runner of the first one can begin, on
// this machine or on any, and the image passes as the second one. Only what is wrong with the image
// for the first one says that the image does not serve it, until the tag has one that does.
func TestWhatOneProfileAsksStopsNoOther(t *testing.T) {
	for given, wrong := range map[string]error{"first": errors.New("the machine has no 64 processors"), "": errNoDocker} {
		t.Run(wrong.Error(), func(t *testing.T) {
			play(t, func(w *world) {
				w.publish(java, "first")
				w.checkingAs(func(_ context.Context, profile, image string) (string, error) {
					if profile == "one" && image == "first" {
						return "", wrong
					}
					return version, nil
				})
				w.serve(Profile{Name: "one", Image: java}, Profile{Name: "two", Image: java}, Profile{Name: "three", Image: java})
				w.wait(time.Minute)
				w.gives("one", given)
				w.gives("two", "first")
				w.gives("three", "first")
				w.checkedWere("first for one", "first for two")
				if why := w.keeper.Missing("one"); given == "" && (why.Code != "image_refused" || !strings.Contains(why.Message, "dockerd")) {
					w.Errorf("the first profile says %+v", why)
				}
				w.publish(java, "second")
				w.wait(time.Hour)
				w.gives("one", "second")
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
				return "", errNoNetwork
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

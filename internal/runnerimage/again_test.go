// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
)

// TestAnImageComesOnceItsMachineIsWell, after hours in which each try failed, and to each of its profiles. A
// registry that failed for as long is asked no sooner for it.
func TestAnImageComesOnceItsMachineIsWell(t *testing.T) {
	checks := func(w *world) func() {
		w.checking(func(ctx context.Context, _ string) (string, error) {
			return "", cmp.Or(after(ctx, 10*time.Minute), errors.New("no network could be made"))
		})
		return func() { w.checking(func(context.Context, string) (string, error) { return version, nil }) }
	}
	breaks := func(call enginetest.Call, fault enginetest.Fault) func(w *world) func() {
		return func(w *world) func() { return w.engine.Break(call, fault) }
	}
	for name, c := range map[string]struct {
		fails func(w *world) (mend func())
		want  string
	}{
		"the last check of before goes on":      {checks, "first"},
		"the engine went away in each question": {breaks(enginetest.Digest, enginetest.Always(engine.ErrUnavailable)), "first"},
		"the engine gave no answer":             {breaks(enginetest.Everything, enginetest.Never()), "first"},
		"the registry failed":                   {breaks(enginetest.Digest, enginetest.Always(errors.New("503"))), ""},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, func(w *world) {
				w.publish(java, "first")
				mend := c.fails(w)
				w.serve(ofJava, Profile{Name: "large", Image: java})
				w.wait(5*time.Hour + 50*time.Minute)
				mend()
				w.keeper.Mended()
				w.wait(10 * time.Minute)
				w.gives("java", c.want)
				w.gives("large", c.want)
				w.wait(time.Hour)
				w.gives("java", "first")
			})
		})
	}
}

// TestAMachineThatComesAndGoes has no registry asked at each turn, and one that goes away each night has
// its image a minute after it is back, however often it did.
func TestAMachineThatComesAndGoes(t *testing.T) {
	play(t, func(w *world) {
		pinned := w.publish(java, "first")
		away := func() (back func()) { return w.engine.Break(enginetest.Pull, enginetest.Always(engine.ErrUnavailable)) }
		back := away()
		w.serve(Profile{Name: "java", Image: java})
		for range 12 * 60 {
			w.wait(time.Minute)
			w.keeper.Mended()
		}
		if n := w.engine.Calls(enginetest.Pull); n < 12 || n > 24 {
			w.Errorf("in half a day it pulled %d times", n)
		}
		back()
		w.wait(time.Hour)
		for range 7 {
			back = away()
			w.prune(pinned)
			w.wait(8 * time.Hour)
			back()
			w.keeper.Mended()
			w.wait(time.Minute)
			w.gives("java", "first")
		}
	})
}

// TestAPullHasTheRoomThatItGets at once: that of a disk that something else had filled, and more than it
// had when it filled the disk itself, however much there was when its registry failed. Jobs that come and
// go give it no more.
func TestAPullHasTheRoomThatItGets(t *testing.T) {
	play(t, func(w *world) {
		w.publish(java, "first")
		var begun []time.Duration
		var goesOn, fits atomic.Bool
		start := time.Now()
		w.asking(func(ctx context.Context, call enginetest.Call, _ string) error {
			if call != enginetest.Pull || fits.Load() {
				return nil
			}
			begun = append(begun, time.Since(start).Round(10*time.Minute))
			if len(begun) == 1 {
				w.frees(40 << 30)
				return errors.New("503 from the registry")
			}
			goesOn.Store(true)
			defer goesOn.Store(false)
			w.lower(true)
			<-ctx.Done()
			return ctx.Err()
		})
		w.serve(Profile{Name: "java", Image: java})
		for minute := range int64(8 * 60) {
			if w.wait(time.Minute); !goesOn.Load() {
				w.frees((36 + minute%8) << 30)
				w.keeper.Mended()
			}
		}
		if want := []time.Duration{0, 0, 0, 2 * time.Hour, 6 * time.Hour}; !slices.Equal(begun, want) {
			w.Errorf("the pulls were begun after %v, want %v", begun, want)
		}
		fits.Store(true)
		w.frees(60 << 30)
		w.wait(time.Minute)
		w.gives("java", "first")
	})
}

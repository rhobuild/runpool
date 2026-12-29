// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"context"
	"errors"
	"os"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller"
)

// TestASignalStopsAndTheSecondEnds. After one that comes before the controller runs it never does. The
// signals are of the system, since whoever stops a container sends one.
func TestASignalStopsAndTheSecondEnds(t *testing.T) {
	path := written(t, asked)
	for _, s := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		send := func() {
			if err := syscall.Kill(os.Getpid(), s); err != nil {
				t.Error(err)
			}
		}
		stops := on(t, begins, func(stop <-chan struct{}, _ controller.Parts) error { send(); <-stop; return nil })
		cut := on(t, func(ctx context.Context) error { send(); <-ctx.Done(); return ctx.Err() }, nil)
		late := on(t, func(ctx context.Context) error { send(); <-ctx.Done(); return nil }, nil) // It would end with a panic if it ran.
		hangs := on(t, begins, func(stop <-chan struct{}, _ controller.Parts) error { send(); <-stop; send(); select {} })
		for name, tc := range map[string]struct {
			with served
			code int
		}{"it runs": {stops, 0}, "it starts": {cut, 0}, "it has just started": {late, 0}, "it hangs": {hangs, 128 + int(s)}} {
			if code := silent().run(t.Context(), []string{"serve", "--config", path}, silent().serve(tc.with)); code != tc.code {
				t.Errorf("%s: after %s it ends with %d; want %d", name, s, code, tc.code)
			}
		}
	}
}

// held takes no word until it is let go.
type held chan struct{}

func (h held) Write(text []byte) (int, error) { <-h; return len(text), nil }

// TestWhatHangsHoldsNoEnd: neither the log, which may be why the controller ends, nor the controller
// itself once it was told to stop, though it has the 35 seconds that it may need. Whoever stops its
// container ends it after 45. At a second signal nothing is waited for.
func TestWhatHangsHoldsNoEnd(t *testing.T) {
	for name, tc := range map[string]struct {
		signals, code int
		lasts, within time.Duration // the work, and the whole until the end
	}{
		"it cannot go on":  {signals: 0, code: 1, within: 5 * time.Second},
		"the stop is slow": {signals: 1, code: 0, lasts: 35 * time.Second, within: 35 * time.Second},
		"the stop hangs":   {signals: 1, code: 1, lasts: time.Hour, within: 45 * time.Second},
		"two signals":      {signals: 2, code: 128 + 15, lasts: time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				out, sent, began := make(held), make(chan os.Signal, 2), time.Now()
				defer close(out)
				for range tc.signals {
					sent <- syscall.SIGTERM
				}
				code := Command{Err: out}.obey(t.Context(), sent, logTo(out, config.Log{Level: config.LevelInfo}), func(context.Context, <-chan struct{}) error {
					if tc.signals == 0 {
						return errors.New("it stands still")
					}
					select {
					case <-time.After(tc.lasts):
					case <-out:
					}
					return nil
				})
				if took := time.Since(began); code != tc.code || took > tc.within {
					t.Errorf("it ends with %d after %s; want %d within %s", code, took, tc.code, tc.within)
				}
			})
		})
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package account

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/runners"
)

// TestEachRequestToWaitIsHeard, wherever it is among other errors, with the longest time that
// one of them asks for. The credential that it is of rests, and no other.
func TestEachRequestToWaitIsHeard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, config.Credential{Name: "other", GitHubTokenFile: "other"})
		w.write("token", simulator.Token)
		client := w.client("token", app)
		after := func(fault simulator.Fault) error {
			mend := w.github.Break(simulator.Address, fault)
			defer mend()
			_, err := client.Address(t.Context())
			if err == nil {
				t.Fatal("GitHub answered in spite of the fault")
			}
			return err
		}
		some := after(simulator.Limited(1, 14*time.Minute))
		more := after(simulator.Limited(1, 40*time.Minute))
		bare := after(simulator.Limited(1, 0))
		refused, silent := after(simulator.Always(http.StatusUnauthorized)), after(simulator.Never())
		busy := &githubactions.Error{Op: "ask", Status: http.StatusServiceUnavailable, RetryAfter: 20 * time.Minute}
		ours := errors.New("a mistake")
		for name, tc := range map[string]struct {
			err   error
			asks  bool
			long  time.Duration
			rests time.Duration
		}{
			"alone":                 {some, true, 14 * time.Minute, 14 * time.Minute},
			"with no time":          {bare, true, 0, time.Minute},
			"after a refusal":       {errors.Join(refused, some), true, 14 * time.Minute, 14 * time.Minute},
			"before a refusal":      {errors.Join(some, refused), true, 14 * time.Minute, 14 * time.Minute},
			"after a silence":       {errors.Join(silent, some), true, 14 * time.Minute, 14 * time.Minute},
			"after a shorter one":   {errors.Join(some, more), true, 40 * time.Minute, 40 * time.Minute},
			"after a longer one":    {errors.Join(more, some), true, 40 * time.Minute, 40 * time.Minute},
			"after one with none":   {errors.Join(bare, some), true, 14 * time.Minute, 14 * time.Minute},
			"of one that is no 429": {busy, true, 20 * time.Minute, 20 * time.Minute},
			"deep in another":       {fmt.Errorf("%w; %w", ours, fmt.Errorf("it: %w", errors.Join(refused, some))), true, 14 * time.Minute, 14 * time.Minute},
			"a mistake":             {err: ours},
			"a refusal":             {err: refused},
			"a silence":             {err: silent},
		} {
			told := w.Heard("token", client, tc.err)
			limit, asks := errors.AsType[*runners.Limited](told)
			if asks != tc.asks || asks && limit.For != tc.long || told.Error() != tc.err.Error() {
				t.Errorf("%s: it is told as %+v, and asks to wait: %t; want %t for %s, in the same words", name, told, asks, tc.asks, tc.long)
			}
			if rests := max(0, time.Until(w.Hold("token").Until())); rests != tc.rests {
				t.Errorf("%s: the credential rests for %s; want %s", name, rests, tc.rests)
			}
			if time.Until(w.Hold("other").Until()) > 0 {
				t.Errorf("%s: another credential rests", name)
			}
			pass(time.Hour)
		}
		if told := w.Heard("token", client, nil); told != nil {
			t.Errorf("no error is told as %v", told)
		}
	})
}

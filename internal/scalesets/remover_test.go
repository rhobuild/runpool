// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/runners"
)

// TestASilentServerIsAskedForOneSetAlone, however many it has: whoever removes an instance waits for each
// answer. The others are not taken for sets that no credential reaches, and another server is asked.
func TestASilentServerIsAskedForOneSetAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const mine = "https://ghes.example.com/octo-org"
		w := newWorld(t, entry(one, "", small, big), entry(other, "", small), entry(mine, "ci", small))
		w.targets[mine] = &target{githubID: 301, groups: w.targets[org].groups}
		w.run(10 * time.Minute)
		w.calls = nil
		w.fails = func(c call) error {
			if c.url != mine && c.what != "credential" {
				return silence()
			}
			return nil
		}
		var hold runners.Hold
		by := NewRemover(w.entries, func(_ context.Context, credential, url string) (GitHub, error) {
			return client{w, credential, url}, nil
		}, func(string) *runners.Hold { return &hold })
		for _, r := range w.book.rows {
			f, err := by.Find(t.Context(), r)
			if there := r.Target.URL == mine; f.There != there || (err == nil) != there || unreachable(err) {
				t.Errorf("of the set at %s it says %t, %v", r.Target.URL, f.There, err)
			}
		}
		if n := w.count("target id"); n != 2 {
			t.Errorf("the two servers are asked %d times for a target", n)
		}
	})
}

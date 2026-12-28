// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// TestAStopIsNoFault of what is waited for as it comes: no set and no target is told to lack its
// credential, and the log has nothing of it.
func TestAStopIsNoFault(t *testing.T) {
	for name, tc := range map[string]struct {
		waits   call
		entries []Entry // of the controller that is stopped
	}{
		"the secret for a set that serves": {call{what: "credential", url: one}, []Entry{entry(one, "", small)}},
		"the secret for one that goes":     {call{what: "credential", url: one}, []Entry{entry(other, "", big)}},
		"the store":                        {call{what: "scale sets"}, []Entry{entry(one, "", small)}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, entry(one, "", small))
				w.run(10 * time.Minute)
				w.entries = tc.entries
				waited := false
				w.fails = func(c call) error {
					if c.what == tc.waits.what && c.url == tc.waits.url {
						waited = true
						<-time.After(3 * time.Minute) // The stop comes meanwhile.
						return context.DeadlineExceeded
					}
					return nil
				}
				for range 20 { // Chance has a part in what is done of two things that are due at once.
					w.run(150 * time.Second)
				}
				if wrong := w.codes(); len(wrong) > 0 || w.log.String() != "" || !waited {
					t.Errorf("the state says %v and the log %q; it was waited for: %t", wrong, w.log.String(), waited)
				}
			})
		})
	}
}

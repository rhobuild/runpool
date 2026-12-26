// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package live_test

import (
	"errors"
	"os"
	"testing"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/live"
)

// The programs that a suite starts inherit its environment, and none of them has a
// use for the key.
func TestTheKeyLeavesTheEnvironment(t *testing.T) {
	const theApp, itsKey = "RUNPOOL_CONTRACT_APP_CLIENT_ID", "RUNPOOL_CONTRACT_APP_PRIVATE_KEY"
	for name, test := range map[string]struct {
		app, key string
		given    bool
	}{"both": {"an app", "a key", true}, "no key": {"an app", "", false}, "no app": {"", "a key", false}} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(theApp, test.app)
			t.Setenv(itsKey, test.key)
			app, err := live.Given()
			if test.given && (err != nil || app.ID != test.app || app.Key.IsZero()) || !test.given && !errors.Is(err, live.ErrNoApp) {
				t.Errorf("it gave %+v and %v", app, err)
			}
			if key, there := os.LookupEnv(itsKey); test.given && there {
				t.Errorf("the environment still has a key of %d bytes", len(key))
			}
		})
	}
}

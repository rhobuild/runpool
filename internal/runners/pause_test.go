// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"testing"
	"testing/synctest"
	"time"
)

// TestARowHoldsASetNoLongerThanItsFailures: the clock of the machine may be put back while
// no controller runs, and the row has a moment of the clock before.
func TestARowHoldsASetNoLongerThanItsFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		failures    int
		left, waits time.Duration
	}{
		"a clock that was a day ahead":  {1, 24*time.Hour + 30*time.Second, 30 * time.Second},
		"the same, after many failures": {7, 24*time.Hour + 10*time.Minute, 10 * time.Minute},
		"the rest of a wait":            {2, 20 * time.Second, 20 * time.Second},
		"a wait that is over":           {2, -time.Hour, -time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, at := New(Parts{Hold: new(Hold)}, Standing{tc.failures, time.Now().Add(tc.left)}).Next()
				if waits := time.Until(at); waits != tc.waits {
					t.Errorf("the next start waits %s; want %s", waits, tc.waits)
				}
			})
		})
	}
}

// TestAWaitThatARowGaveIsOfTheProgram: with the moment of the row a clock that is put
// back while the program runs would make the set wait for the difference. A time of Go
// has its part of the program's own clock until Round takes it away.
func TestAWaitThatARowGaveIsOfTheProgram(t *testing.T) {
	row := Standing{Failures: 1, StartRetryAt: time.Now().Round(0).Add(20 * time.Second)}
	if _, at := New(Parts{Hold: new(Hold)}, row).Next(); at == at.Round(0) {
		t.Error("the next start goes by the clock of the machine")
	}
}

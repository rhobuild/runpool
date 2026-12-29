// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// TestAnotherStartAsksAgain each cause, since a yes of the last controller holds nothing.
func TestAnotherStartAsksAgain(t *testing.T) {
	t.Parallel()
	judge(t, func(j *judged) {
		j.yes()
		j.is("the first run", "")
		passes(time.Hour)
		j = j.restart()
		j.is("the next one", starting)
		j.yes()
		j.is("the next one, after three yes", "")
	})
}

// TestANoIsShownUntilItsCauseSpeaks again, over each start and with its moment.
func TestANoIsShownUntilItsCauseSpeaks(t *testing.T) {
	t.Parallel()
	for its, code := range map[cause]string{causeDisk: diskLow, causeNetworks: networksUnread, causeIsolation: isolationFailed} {
		t.Run(code, func(t *testing.T) {
			judge(t, func(j *judged) {
				j.yes()
				passes(time.Minute)
				j.No(its, code, "a reason")
				j.is("a no", code)
				was := j.row().Admission
				for c := range everyCause {
					passes(time.Minute)
					j.end()
					store := j.store.Restart()
					mend := store.Break(statetest.Reads, statetest.Always(errDisk))
					j = judging(j.T, store)
					passes(time.Minute) // It is not known yet what the last run left, so nothing is written.
					mend()
					if cause(c) != its {
						j.Yes(cause(c), always)
					}
					passes(10 * time.Second)
					j.is("a start after a no", code)
					if now := j.row().Admission; now != was {
						j.Errorf("the store has %+v; want %+v", now, was)
					}
				}
				if j.logged("as the last controller ended") != 1 || j.logged("level=WARN") != 1 { // that the state could not be read
					j.Errorf("what the last run found is told as %s", j.said.String())
				}
				j.No(its, code, "another reason")
				j.is("the same no", code)
				if j.logged("another reason") != 1 {
					j.Errorf("the log does not have what this run found: %s", j.said.String())
				}
				if a := j.row().Admission; a.ChangedAt != was.ChangedAt || a.Message != "another reason" {
					j.Errorf("the store has %+v; want it since %s", a, was.ChangedAt)
				}
				j.end()
				store := j.store.Restart()
				mend := store.Break(statetest.Reads, statetest.Always(errDisk))
				j = judging(j.T, store)
				j.Yes(its, always) // It comes before the store says what the last run left.
				mend()
				passes(10 * time.Second)
				j.is("once its cause says yes", starting)
			})
		})
	}
}

// TestAStartThatEndedEarlyLeavesNoReason: that a cause had not spoken yet is no word of it, which
// would be a warning in the next start and hide who has not spoken there.
func TestAStartThatEndedEarlyLeavesNoReason(t *testing.T) {
	t.Parallel()
	judge(t, func(j *judged) {
		j.Yes(causeDisk, always)
		j.Yes(causeNetworks, always)
		j.is("while the isolation is checked", starting)
		since := j.row().Admission.ChangedAt
		passes(time.Minute)
		j = j.restart()
		j.Yes(causeDisk, always)
		passes(time.Hour)
		j.is("the next start", starting)
		if a := j.row().Admission; !strings.Contains(a.Message, "networks") || a.ChangedAt != since {
			j.Errorf("the networks were not read for an hour, and the store has %+v; want it since %s", a, since)
		}
		if j.logged("level=WARN") != 0 {
			j.Errorf("a start with nothing wrong warns: %s", j.said.String())
		}
	})
}

// TestOnlyWhoLooksJudgesTheMachine: a controller that shows what the last one said has not got as far as
// to look, and one that finds the same has. Else one that ends again and again is never told, or one that
// works is.
func TestOnlyWhoLooksJudgesTheMachine(t *testing.T) {
	t.Parallel()
	judge(t, func(j *judged) {
		starts := func() {
			if err := j.store.Update(j.Context(), (*state.Tx).RecordControllerStarted); err != nil {
				j.Fatal(err)
			}
		}
		starts()
		j.No(causeDisk, diskLow, "9 MiB")
		j.is("a no", diskLow)
		first := time.Now()
		for range 2 {
			j = j.restart()
			starts()
			j.Yes(causeNetworks, always)
			j.is("a start after it", diskLow)
			if since := j.row().StartingSince; !since.Equal(first) {
				j.Errorf("nobody looked since %s, and the store has %s", first, since)
			}
			passes(time.Minute)
		}
		j.No(causeDisk, diskLow, "9 MiB")
		j.is("the same no", diskLow)
		if since := j.row().StartingSince; !since.IsZero() {
			j.Errorf("this start looked, and the store has none since %s", since)
		}
	})
}

// TestAStopOpensNothing: what goes on until its end may still say yes. The store says that the
// machine is closed, and why, and the next start takes up a no and not the stop.
func TestAStopOpensNothing(t *testing.T) {
	t.Parallel()
	judge(t, func(j *judged) {
		j.yes()
		j.No(causeDisk, diskLow, "9 MiB")
		j.is("a no", diskLow)
		since := j.row().Admission.ChangedAt
		passes(time.Minute)
		j.Leave()
		j.is("the stop, after a no", diskLow)
		if a := j.row().Admission; a.ChangedAt != since {
			j.Errorf("the store has %+v; want it since %s", a, since)
		}
		j.Yes(causeDisk, always)
		j.is("a yes during the stop", stopping)

		j = j.restart()
		j.is("the next start", starting)
		j.yes()
		j.is("the next start, after three yes", "")
		j.Leave()
		if open, _ := j.told(); open {
			j.Error("the pool is open")
		}
		j.is("the stop", stopping)
		j.yes()
		j.is("three yes during the stop", stopping)
		if _, turns := j.told(); turns != 2 || j.logged("level=WARN") != 0 {
			j.Errorf("the pool was told something %d times, and the log has %s", turns, j.said.String())
		}

		j = j.restart()
		j.Leave()
		j.is("a stop before any cause spoke", stopping)
	})
}

// TestAStopWaitsForNoStore, which may never answer, and is not told as a store that refuses.
func TestAStopWaitsForNoStore(t *testing.T) {
	t.Parallel()
	judge(t, func(j *judged) {
		j.yes()
		j.store.Break(statetest.Writes, statetest.Never())
		j.Leave()
		passes(time.Second)
		began := time.Now()
		if j.end(); time.Since(began) != 0 || j.logged("the state does not take") != 0 {
			j.Errorf("it ended after %s, and the log has %s", time.Since(began), j.said.String())
		}
	})
}

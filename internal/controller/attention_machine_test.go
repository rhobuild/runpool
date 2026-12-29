// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state"
)

// walls are those between the jobs and the machine, which fail for some time, as the last check found.
func walls(since, checked time.Duration) change {
	return func(s *Seen) {
		s.Host.IsolationFailures, s.Host.IsolationFailingSince, s.Host.IsolationCheckedAt = []string{"host_hears_no_job"}, ago(since), ago(checked)
	}
}

// passed is a machine that takes jobs since its check passed, which it could not before.
func passed(since time.Duration) change {
	return func(s *Seen) { s.Host.IsolationCheckedAt, s.Host.Admission.ChangedAt = ago(since), ago(since) }
}

// series has the first of some controllers that end one after the other begin some time ago.
func series(since time.Duration) change {
	return func(s *Seen) { s.Host.StartingSince = ago(since) }
}

// TestWhatIsToldOfAMachineThatIsNotSafe, or not known to be, and of what fails besides.
func TestWhatIsToldOfAMachineThatIsNotSafe(t *testing.T) {
	t.Parallel()
	const minute = time.Minute
	finished := runnerIs(state.RunnerFinished, func(one *state.Runner) { one.FinishedAt = ago(time.Hour) })
	registered := runnerIs(state.RunnerRegistered, func(*state.Runner) {})
	checks := runnerIs(state.RunnerProvisioned, func(one *state.Runner) { one.ScaleSetID = 0 })
	noImage := func(s *Seen) { s.Images = nil }
	inside := func(s *Seen) { // what the same trouble of this machine shows elsewhere
		for _, does := range []change{startsFail(0), finished, imageIs("new", state.ImageCandidate, "image_unchecked", time.Hour)} {
			does(s)
		}
	}
	outside := func(s *Seen) { // and that of the network
		for _, does := range []change{setFails(2, "github_failing", time.Hour), setSilent(0, "503", time.Hour), imageIs(java, state.ImageCandidate, "registry_failing", time.Hour)} {
			does(s)
		}
	}
	areTold(t, map[string]look{
		"it lets a job out":                {is: changes{shut(isolationFailed, minute), walls(minute, minute), inside}, told: "isolation_failed", says: "why", since: minute},
		"another cause is before it":       {is: changes{shut(diskLow, minute), walls(time.Hour, 0), inside}, told: "disk_low; isolation_failed"},
		"the last controller found that":   {is: changes{shut(isolationFailed, time.Hour), walls(time.Hour, 10*minute), heard(9 * minute)}},
		"and this one does":                {is: changes{shut(isolationFailed, minute), walls(time.Hour, minute), heard(9 * minute)}, told: "isolation_failed", since: time.Hour},
		"nobody can check it":              {is: changes{shut(isolationUnchecked, 10*minute), inside, outside, lastSign(0, "why", state.LoopCount, state.LoopRunner)}, told: "isolation_unchecked", says: "why", since: 10 * minute},
		"not for long":                     {is: changes{shut(isolationUnchecked, 9*minute), inside, outside}},
		"the last controller could not":    {is: changes{shut(isolationUnchecked, time.Hour), heard(9 * minute)}},
		"a person has to do more":          {is: changes{shut(isolationUnchecked, time.Hour), setFails(2, "credential_refused", 0)}, told: "isolation_unchecked; credential_refused " + other},
		"it passed some minutes ago":       {is: changes{passed(10 * minute), outside}},
		"and what is outside fails on":     {is: changes{passed(11 * minute), setFails(2, "github_failing", time.Hour)}, told: "github_failing " + other},
		"a registry began to fail later":   {is: changes{passed(30 * minute), imageIs(java, state.ImageCandidate, "registry_failing", 20*minute)}, told: "registry_failing ghcr.io"},
		"only the image before serves":     {is: changes{shut(isolationUnchecked, time.Hour), noImage, imageIs("new", state.ImagePrevious, "", 0)}, told: "isolation_unchecked"},
		"no image serves":                  {is: changes{shut(isolationUnchecked, time.Hour), noImage, imageIs("new", state.ImageFailed, "image_refused", 0)}, told: "image_refused new"},
		"none comes in some short starts":  {is: changes{shut(starting, time.Hour), series(30 * minute), heard(5 * minute), noImage, imageIs("new", state.ImageCandidate, "", time.Hour)}, told: "image_pending new"},
		"its check waits for a job":        {is: changes{shut(starting, time.Hour), heard(time.Hour), registered, startsFail(0)}},
		"it goes on, after it waited":      {is: changes{shut(starting, time.Hour), heard(time.Hour), registered, checks}},
		"nobody says anything":             {is: changes{shut(starting, 10*minute)}, told: starting, says: "why", since: 10 * minute},
		"a loop that stopped keeps it":     {is: changes{shut(starting, time.Hour), lastSign(5*minute, "", state.LoopNetwork)}, told: "loop_stopped network"},
		"a loop that fails does":           {is: changes{shut(starting, time.Hour), lastSign(0, "why", state.LoopRunner)}, told: "loop_failing runner"},
		"each ends before it looks at all": {is: changes{shut(starting, time.Hour), series(11 * minute), heard(minute / 2), lastSign(minute, ""), registered}, told: starting, says: "began again", since: 11 * minute},
		"the last controller ended on a full disk": {
			is: changes{shut(diskLow, time.Hour), series(11 * minute), heard(minute / 2), lastSign(minute, "")}, told: starting, says: "began again", since: 11 * minute,
		},
		"and this one has not looked yet": {is: changes{shut(diskLow, time.Hour), series(minute), heard(minute), registered}},
		"and the machine has no image":    {is: changes{shut(starting, time.Hour), series(11 * minute), heard(minute / 2), lastSign(minute, ""), noImage}, told: starting},
	})
}

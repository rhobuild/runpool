// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator_test

import (
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

// GitHub's own machines run a job that asks for one of their labels and nothing else. Who
// gets it when a set holds that label too is what a test may change.
func TestAWordOfGitHubGoesToItsOwnMachines(t *testing.T) {
	const theirs, sets, nobody = "GitHub Actions", "a set", ""
	for name, c := range map[string]struct {
		hosted simulator.Hosted
		room   int
		asks   simulator.Job
		want   string
	}{
		"with room":                       {simulator.HostedAlways, 1, simulator.Job{Labels: []string{"ubuntu-24.04"}}, theirs},
		"with room, which counts":         {simulator.HostedWithNoRoom, 1, simulator.Job{Labels: []string{"Ubuntu-24.04"}}, sets},
		"with none, which counts":         {simulator.HostedWithNoRoom, 0, simulator.Job{Labels: []string{"ubuntu-24.04"}}, theirs},
		"with room, for the sets":         {simulator.HostedNever, 1, simulator.Job{Labels: []string{"ubuntu-24.04"}}, sets},
		"with none, for the sets":         {simulator.HostedNever, 0, simulator.Job{Labels: []string{"ubuntu-24.04"}}, nobody},
		"a label that no set holds":       {simulator.HostedNever, 1, simulator.Job{Labels: []string{"ubuntu-latest"}}, theirs},
		"one beside a label of the set":   {simulator.HostedAlways, 1, simulator.Job{Labels: []string{"ubuntu-24.04", "large"}}, sets},
		"one beside a label of nobody":    {simulator.HostedAlways, 1, simulator.Job{Labels: []string{"ubuntu-24.04", "java"}}, nobody},
		"one in a group":                  {simulator.HostedAlways, 1, simulator.Job{Labels: []string{"ubuntu-24.04"}, Group: "Default"}, sets},
		"a label that is not of GitHub's": {simulator.HostedAlways, 1, simulator.Job{Labels: []string{"large"}}, sets},
	} {
		bubble(t, func(b *simulator.Behavior) { b.Hosted = c.hosted }, func(t *testing.T, w *world) {
			w.service(repository).make(1, "linux", "ubuntu-24.04", "large")
			w.roomy(repository, map[string]int{"linux": c.room}, "linux")
			c.asks.Repository, c.asks.Lasts = repository, time.Minute
			run := w.Queue(c.asks)
			w.pass(30 * time.Second)
			now, got := w.Job(run), nobody
			switch {
			case now.Set == "linux":
				got = sets
			case strings.HasPrefix(now.Runner, theirs) && !now.Started.IsZero() && now.Ended.IsZero():
				got = theirs
			}
			if got != c.want {
				t.Errorf("%s: %q has it, as %+v; want %q", name, got, now, c.want)
			}
			w.pass(time.Minute)
			if now := w.Job(run); (now.Result == simulator.Succeeded) != (c.want == theirs) {
				t.Errorf("%s: a minute later it is %+v", name, now)
			}
		})
	}
	bubble(t, nil, func(t *testing.T, w *world) {
		for _, lasts := range []time.Duration{0, time.Minute} { // before a machine has it, and after
			run := w.Queue(simulator.Job{Repository: repository, Labels: []string{"ubuntu-24.04"}, Lasts: time.Minute})
			w.pass(lasts / 2)
			w.Cancel(run)
			w.pass(2 * time.Minute)
			if now := w.Job(run); now.Result != simulator.Canceled || now.Started.IsZero() != (lasts == 0) {
				t.Errorf("a run that was cancelled is %+v", now)
			}
		}
	})
}

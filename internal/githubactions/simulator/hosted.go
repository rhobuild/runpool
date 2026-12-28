// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import (
	"fmt"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/labels"
)

// boots is how long a machine of GitHub's own takes to begin a job.
const boots = 10 * time.Second

// keeps reports whether a job goes to a machine of GitHub's own, which has one
// label alone, and not to a set. roomed says that a set that holds the label has
// room for it.
func (g *GitHub) keeps(j *job, roomed bool) bool {
	if len(j.Labels) != 1 || !labels.GitHubs(j.Labels[0]) || j.Group != "" {
		return false
	}
	if !slices.ContainsFunc(g.sets, func(s *scaleSet) bool { return g.serves(s, j) }) {
		return true
	}
	return g.behavior.Hosted == HostedAlways || g.behavior.Hosted == HostedWithNoRoom && !roomed
}

// host runs a job on a machine of GitHub's own, of which no set hears. One that
// does not say how long it runs ends as soon as it begins.
func (g *GitHub) host(j *job) {
	j.state = hosted
	g.after(boots, func() {
		if j.state != hosted {
			return
		}
		j.Runner, j.Started = fmt.Sprintf("GitHub Actions %d", g.next()), time.Now()
		g.after(j.Lasts, func() {
			if j.state == hosted {
				g.end(j, Succeeded)
			}
		})
	})
}

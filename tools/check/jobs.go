// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"os"
	"slices"
	"time"
)

// realJobs is the suite whose jobs GitHub sends. None of its tests may skip, so without the
// App of the test organization it does not hold.
const realJobs = "test/e2e/jobs"

// jobsLimit is for the whole call, and over the time of the suite.
const jobsLimit = 50 * time.Minute

// answers is the suite that asks the real GitHub each question, and answersLimit is over the
// time of all its rounds.
const (
	answers      = "test/contract/githubactions/answers"
	answersLimit = 100 * time.Minute
)

// withGitHub is what a suite runs with that asks the real GitHub: an environment, and what
// the one of the call says of GitHub. A tree keeps every name of Runpool's from what it
// starts, so these suites alone are given them back.
func withGitHub(environment []string, whole time.Duration) where {
	w := where{environment: slices.Clone(environment), whole: whole}
	for _, name := range []string{"RUNPOOL_CONTRACT_APP_CLIENT_ID", "RUNPOOL_CONTRACT_APP_PRIVATE_KEY", "RUNPOOL_CONTRACT_WHOLE"} {
		w.environment = append(w.environment, name+"="+os.Getenv(name))
	}
	return w
}

// judgeJobs gives the image to the engine and runs jobs of GitHub in its capsules.
func judgeJobs(ctx context.Context, t *tree, _ asked) verdict {
	v := verdict{unit: "tests"}
	if !thrownAway() {
		v.left = []string{realJobs + ", which starts containers with every right and needs a machine that GitHub throws away"}
		return v
	}
	t = t.over(anyPlatform...)
	image, architecture := t.built(ctx, &v)
	if image == nil {
		return v
	}
	if v.err = t.load(ctx, image, architecture, tagOf("image")); v.err != nil {
		return v
	}
	return t.tested(ctx, asked{packages: []string{t.path(realJobs)}}, withGitHub(atWork.environment, 45*time.Minute))
}

// judgeAnswers asks the real GitHub. It starts no container, so any machine serves.
func judgeAnswers(ctx context.Context, t *tree, _ asked) verdict {
	return t.tested(ctx, asked{packages: []string{t.path(answers)}}, withGitHub([]string{"CGO_ENABLED=0"}, 90*time.Minute))
}

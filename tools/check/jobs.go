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

// withGitHub is what the suite runs with: the image, and the App that the environment of the
// call has. A tree keeps every name of Runpool's from what it starts, so this suite alone is
// given them back.
func withGitHub() where {
	w := where{environment: slices.Clone(atWork.environment), whole: 45 * time.Minute}
	for _, name := range []string{"RUNPOOL_CONTRACT_APP_CLIENT_ID", "RUNPOOL_CONTRACT_APP_PRIVATE_KEY"} {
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
	return t.tested(ctx, asked{packages: []string{t.path(realJobs)}}, withGitHub())
}

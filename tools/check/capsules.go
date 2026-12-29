// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"os"
	"time"
)

// inCapsules is the check of the image at its work, and capsules its suite.
const (
	inCapsules = "capsules"
	capsules   = "test/contract/capsule"
)

// capsulesLimit is under that of its job, which installs the engine and makes the image
// before.
const capsulesLimit = 10 * time.Minute

// atWork is what the suite runs with: the name that the image has on the engine.
var atWork = where{
	environment: []string{"CGO_ENABLED=0", "RUNPOOL_IMAGE_CONTRACT=" + tagOf("image")},
	whole:       8 * time.Minute, // the tests that have the machine for themselves go one after the other
}

// needsThrownAway is why a suite is left on every other machine.
const needsThrownAway = ", which starts containers with every right and needs a machine that GitHub throws away"

// thrownAway says that GitHub hosts this machine, which ends with its job.
func thrownAway() bool {
	return os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted"
}

// judgeCapsules gives the image to the engine of the machine that was named, and holds its
// programs there to what they promise of a job. The suite starts that engine again, so it
// is for no machine that stays, also when that has the engine.
func judgeCapsules(ctx context.Context, t *tree, ask asked) verdict {
	v := verdict{unit: "tests"}
	if !thrownAway() {
		v.left = []string{capsules + needsThrownAway}
		return v
	}
	t = t.over(anyPlatform[0], "DOCKER_CONTEXT=default")
	image, architecture := t.built(ctx, &v)
	if image == nil {
		return v
	}
	if _, _, v.err = t.isOn(ctx, ask.machine); v.err != nil {
		return v
	}
	if v.err = errors.Join(t.load(ctx, image, architecture, tagOf("image")), t.pullBases(ctx, capsules+"/Dockerfile")); v.err != nil {
		return v
	}
	return t.suite(ctx, capsules, atWork)
}

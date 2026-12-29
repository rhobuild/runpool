// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"
)

// The suites that ask the real GitHub, each with the limit of its call. None of their tests
// may skip, so without the values that its workflow gives no suite holds.
const (
	// realJobs is the one whose jobs GitHub sends to a controller in the image of this tree.
	realJobs  = "test/e2e/jobs"
	jobsLimit = 50 * time.Minute

	// answers asks each question that Runpool rests on, in several rounds.
	answers      = "test/contract/githubactions/answers"
	answersLimit = 100 * time.Minute

	// contract holds what the client of GitHub's scale sets rests on. Its observations, of
	// what the product does not ask for, have a tag and a call of their own. Each call makes
	// its own tokens, and ends before the hour that they last.
	contract          = "test/contract/githubactions"
	contractLimit     = 40 * time.Minute
	observationsLimit = 17 * time.Minute
)

// toTell is what a call has beyond the tests of its suite: to compile them before, and to
// name after them what hung.
const toTell = 5 * time.Minute

// withGitHub is what a suite runs with that asks the real GitHub: an environment, and each
// variable of the call that a contract reads. A tree keeps every name of Runpool's from what
// it starts, so these suites alone are given them back.
func withGitHub(limit time.Duration, environment ...string) where {
	w := where{environment: slices.Clone(environment), whole: limit - toTell, live: true}
	for _, set := range os.Environ() {
		if strings.HasPrefix(set, "RUNPOOL_CONTRACT_") {
			w.environment = append(w.environment, set)
		}
	}
	return w
}

// judgeJobs gives the image to the engine and has a controller in it serve jobs of GitHub.
func judgeJobs(ctx context.Context, t *tree, _ asked) verdict {
	v := verdict{unit: "tests"}
	if !thrownAway() {
		v.left = []string{realJobs + needsThrownAway}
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
	return t.tested(ctx, asked{packages: []string{t.path(realJobs)}}, withGitHub(jobsLimit, atWork.environment...))
}

// judgeAnswers asks the real GitHub. It starts no container, so any machine serves.
func judgeAnswers(ctx context.Context, t *tree, _ asked) verdict {
	return t.tested(ctx, asked{packages: []string{t.path(answers)}}, withGitHub(answersLimit, "CGO_ENABLED=0"))
}

// judgeContract looks first at the workflows that the suite starts in the repositories of
// GitHub. One that is not the one of this tree ends in seconds what takes a quarter of an
// hour. The suite starts runners of GitHub's on the engine of the machine, and none may stay.
func judgeContract(ctx context.Context, t *tree, _ asked) verdict {
	if !thrownAway() {
		return verdict{unit: "tests", left: []string{contract + needsThrownAway}}
	}
	t = t.over(anyPlatform...)
	with := withGitHub(contractLimit, "CGO_ENABLED=0")
	if v := t.tested(ctx, asked{packages: []string{t.path(contract)}, pattern: "^TestEveryContractFixtureIsInstalled$"}, with); v.code() != holds {
		return v
	}
	return t.suite(ctx, contract, with)
}

// judgeObservations looks at what GitHub does with what the product does not ask for.
func judgeObservations(ctx context.Context, t *tree, _ asked) verdict {
	with := withGitHub(observationsLimit, "CGO_ENABLED=0")
	with.flags = []string{"-tags=" + tags}
	return t.tested(ctx, asked{packages: []string{t.path(contract)}, pattern: "^TestObservation"}, with)
}

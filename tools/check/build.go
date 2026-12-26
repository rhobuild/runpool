// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
	"strings"
)

// examples are the configurations that a reader copies.
var examples = []string{"internal/legacy/config/testdata/example.yaml", "deploy/compose/config.example.yaml"}

// judgePrograms builds the programs as a release does, for each platform that it
// ships and for the ones that a contributor writes on: a build tag that breaks
// one of them breaks here. Then the program of this computer reads the examples.
func judgePrograms(ctx context.Context, t *tree, _ asked) verdict {
	platforms := []string{"linux/amd64", "linux/arm64", "darwin/arm64"}
	here := runtime.GOOS + "/" + runtime.GOARCH
	if !slices.Contains(platforms, here) {
		platforms = append(platforms, here)
	}
	read, wrong, err := t.compile(ctx, platforms...)
	v := verdict{unit: "platforms", read: read, problems: wrong, err: err}
	if v.err != nil || len(v.problems) > 0 {
		return v
	}
	if v.read != len(platforms) {
		v.left = append(v.left, fmt.Sprintf("%d platforms of %d", len(platforms)-v.read, len(platforms)))
	}
	for _, example := range examples {
		o, err := t.start(ctx, t.root, nil, t.path("dist/"+here+"/runpool"), "config", "validate", "--file", example)
		if err != nil {
			v.err = err
			return v
		}
		if o.code != 0 {
			v.problems = append(v.problems, problem{path: example, what: "the program refuses this example",
				detail: strings.Split(o.said(), "\n")})
		}
	}
	return v
}

// compile puts the programs of some platforms in dist/ and gives how many of them
// it did, or what the compiler refuses. It asks nothing of the network, since the
// modules are there. But its GOPROXY is not the one of offline: with off, Go gives a
// commit the version that an earlier build left in the cache of the modules, and not
// the one of its tag.
func (t *tree) compile(ctx context.Context, platforms ...string) (read int, wrong []problem, err error) {
	args := []string{"run", "./tools/build"}
	for _, platform := range platforms {
		args = append(args, "-platform", platform)
	}
	o, err := t.start(ctx, t.root, []string{"GOPROXY=direct", "GOFLAGS=-mod=readonly", "GOWORK=off"}, "go", args...)
	read = len(strings.Fields(o.stdout))
	if err != nil || o.code == 0 {
		return read, nil, err
	}
	if wrong = t.places(o.stderr); len(wrong) == 0 {
		err = fmt.Errorf("the build failed: %s", o.said())
	}
	for i := range wrong {
		wrong[i].compile = true
		wrong[i].detail = nil // the noise of go run
	}
	return read, wrong, err
}

// workflows are the files that GitHub runs, or that a reader copies.
func (t *tree) workflows() []string {
	names := []string{"internal/legacy/test/e2e/controller/testdata/workload.yml", "test/contract/githubactions/place/live/jobs.yml"}
	for _, folder := range []string{".github/workflows", "deploy/workflows"} {
		names = slices.Concat(names, t.with(folder, ".yml"), t.with(folder, ".yaml"))
	}
	return names
}

// shellcheck gives its path. The image of GitHub for Linux has it, so there it
// has to be; elsewhere what it judges is left to that image, and is said.
func shellcheck() (string, error) {
	program, err := exec.LookPath("shellcheck")
	if err != nil && runtime.GOOS != "linux" {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("install the package shellcheck: %w", err)
	}
	return program, nil
}

// judgeWorkflows names each file, since actionlint alone reads only those of
// .github/workflows. pyflakes is off: no workflow holds Python, and actionlint
// would use it on the computers that have it and say nothing on the others.
func judgeWorkflows(ctx context.Context, t *tree, _ asked) verdict {
	v := verdict{unit: "files"}
	program, err := t.tool(ctx, "tools/actionlint", "actionlint")
	if err != nil {
		v.err = err
		return v
	}
	shell, err := shellcheck()
	if err != nil {
		v.err = err
		return v
	}
	names := t.workflows()
	args := slices.Concat([]string{"-no-color", "-pyflakes=", "-shellcheck=" + shell}, names)
	v = t.lint(ctx, nil, program, args...)
	v.unit, v.read = "files", len(names)
	if shell == "" {
		v.waits = append(v.waits, "the shell of each step, since this computer has no shellcheck: GitHub judges it on Linux")
	}
	return v
}

func judgeScripts(ctx context.Context, t *tree, _ asked) verdict {
	names := t.with("", ".sh")
	program, err := shellcheck()
	if err != nil {
		return verdict{unit: "files", err: err}
	}
	if program == "" {
		return verdict{unit: "files", waits: []string{"every script, since this computer has no shellcheck: GitHub judges them on Linux"}}
	}
	v := t.lint(ctx, nil, program, append([]string{"-f", "gcc", "--"}, names...)...)
	v.unit, v.read = "files", len(names)
	return v
}

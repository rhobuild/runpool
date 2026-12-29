// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

// check is one thing that a call judges.
type check struct {
	name  string
	group string // the call that has it, beside its name; empty for its name alone
	what  string
	tools []string      // the folders of the modules of the programs that it runs
	limit time.Duration // of a call that has it
	judge func(context.Context, *tree, asked) verdict
}

// The groups: what reads the tree, what is built or written from it, what runs it,
// and what an engine of Docker answers. Each has a machine of its own on GitHub.
const (
	lint   = "lint"
	made   = "build"
	tests  = "test"
	docker = "docker"
)

// checks is every check that there is, in the order in which they are listed.
var checks = []check{
	{"code", lint, "golangci-lint, with the rules of .golangci.yml, over each Go file", []string{"tools/golangci"}, callLimit, judgeCode},
	{"workflows", lint, "actionlint, with shellcheck in the commands", []string{"tools/actionlint"}, callLimit, judgeWorkflows},
	{"scripts", lint, "shellcheck on each script", nil, callLimit, judgeScripts},
	{"message", lint, "the text of the commit that a change lands as keeps its signature", nil, callLimit, judgeMessage},
	{"programs", made, "the programs compile for each platform, and read the examples", nil, callLimit, judgePrograms},
	{"modules", made, "go.mod and go.sum hold what the code needs and no more", []string{"tools/actionlint", "tools/golangci", "tools/govulncheck", "tools/sqlc"}, callLimit, judgeModules},
	{"sql", made, "the Go code of each store is the one of its queries", []string{"tools/sqlc"}, callLimit, judgeSQL},
	{"reference", made, "the pages of the commands are those of the program", nil, callLimit, judgeReference},
	{"test", tests, "every test that needs no Docker and no GitHub, with the race detector", nil, callLimit, judgeTests},
	{"vulnerabilities", "", "govulncheck: a known fault in what the programs call", []string{"tools/govulncheck"}, callLimit, judgeVulnerabilities},
	{"workflow-safety", "", "zizmor: what a workflow gives to somebody who should not have it", nil, callLimit, judgeSafety},
	{"images", "", "the two images hold the programs that were compiled, and the controller no shell; it needs Docker", nil, callLimit, judgeImages},
	{"image", "", "the image that `go run ./tools/build image` made starts its programs, and a clean checkout gives the same; it needs Docker", nil, imageLimit, judgeImage},
	{inCapsules, "", "the programs of that image do their work in the capsules of jobs, and the network of the machine is after them what it was; only a machine of GitHub runs it", nil, capsulesLimit, judgeCapsules},
	{"answers", "", "what the real GitHub answers to the questions that Runpool rests on; it needs an App of GitHub and its test organization, and RUNPOOL_CONTRACT_WHOLE=true asks as many times as it takes to decide", nil, answersLimit, judgeAnswers},
	{"contract", "", "what the real GitHub does with the scale sets, the sessions and the runners of test/contract/githubactions; it needs the App that the workflow GitHub contract tests gives it, and starts runners on a machine that GitHub throws away", nil, contractLimit, judgeContract},
	{"observations", "", "what the real GitHub does with labels of a scale set that the product does not ask for; it needs the values that contract does, and any machine serves", nil, observationsLimit, judgeObservations},
	{"controller", "", "the controller of version 1 takes jobs of GitHub from its start to its end, in the two images that RUNPOOL_E2E_CONTROLLER_IMAGE and RUNPOOL_E2E_CAPSULE_IMAGE name; it needs a token of GitHub and a repository, and only a machine of GitHub runs it", nil, endToEndLimit, judgeController},
	{"jobs", "", "a controller in the image that `go run ./tools/build image` made serves jobs of GitHub, also after a stop, a kill and a changed file, and gives back what it took; it needs an App of GitHub and its test organization, and only a machine of GitHub runs it", nil, jobsLimit, judgeJobs},
	{docker, docker, "the suites that need a Docker host, and what they leave there", nil, dockerLimit, judgeDocker},
}

func usage() string {
	var b strings.Builder
	b.WriteString("usage: go tool check [lint|build|test|NAME]...\n       go tool check test [-run PATTERN] [PACKAGE]...\n" +
		"       go tool check docker -cell NAME [-controller IMAGE -capsule IMAGE -version VERSION]\n       go tool check capsules -cell NAME\n\n")
	for _, c := range checks {
		group := c.group
		if group == "" {
			group = "-"
		}
		fmt.Fprintf(&b, "  %-16s %-6s %s\n", c.name, group, c.what)
	}
	b.WriteString("\nWith no name it runs lint, build and test. The second column is the group, and - is a check that runs by its name alone.\n" +
		"docker and capsules make networks and containers with every right, so they are for a machine that is thrown away after\n" +
		"them, and name it. With the two images of a release, each by its digest, docker judges those and not the ones of this tree.\n")
	return b.String()
}

// read turns the words of a call into what it asks for.
func read(args []string) (asked, error) {
	if len(args) == 0 {
		args = []string{lint, made, tests}
	}
	if args[0] == tests && (len(args) == 1 || !known(args[1])) {
		return readTests(args[1:])
	}
	if args[0] == docker || args[0] == inCapsules {
		return readCell(args[0], args[1:])
	}
	var a asked
	for _, name := range args {
		if slices.Contains([]string{"-h", "-help", "--help", "help"}, name) {
			return asked{help: true}, nil
		}
		if !known(name) {
			return a, fmt.Errorf("there is no check %q", name)
		}
		if name == docker || name == inCapsules {
			return a, fmt.Errorf("%s is asked for alone", name)
		}
	}
	for _, c := range checks {
		if slices.Contains(args, c.name) || slices.Contains(args, c.group) {
			a.checks = append(a.checks, c)
		}
	}
	return a, nil
}

// readTests reads which tests to run, as go test takes them.
func readTests(args []string) (asked, error) {
	flags := flag.NewFlagSet(tests, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	pattern := flags.String("run", "", "")
	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return asked{help: true}, nil
	case err != nil:
		return asked{}, err
	}
	for _, name := range flags.Args() {
		if strings.HasPrefix(name, "-") {
			return asked{}, fmt.Errorf("%s goes before the packages", name)
		}
	}
	a := asked{pattern: *pattern, packages: flags.Args()}
	a.checks = slices.DeleteFunc(slices.Clone(checks), func(c check) bool { return c.group != tests })
	return a, nil
}

func known(name string) bool {
	return slices.ContainsFunc(checks, func(c check) bool { return name != "" && (c.name == name || c.group == name) })
}

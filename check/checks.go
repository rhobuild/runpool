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
)

// check is one thing that a call judges.
type check struct {
	name  string
	group string // the call that has it, beside its name; empty for its name alone
	what  string
	tools []string // the folders of the modules of the programs that it runs
	judge func(context.Context, *tree, asked) verdict
}

// The groups: what reads the tree, what is built or written from it, and what
// runs it. Each has a machine of its own on GitHub.
const (
	lint  = "lint"
	made  = "build"
	tests = "test"
)

// checks is every check that there is, in the order in which they are listed.
var checks = []check{
	{"code", lint, "golangci-lint, with the rules of .golangci.yml, over each Go file", []string{"tools/golangci"}, judgeCode},
	{"workflows", lint, "actionlint, with shellcheck in the commands", []string{"tools"}, judgeWorkflows},
	{"scripts", lint, "shellcheck on each script", nil, judgeScripts},
	{"message", lint, "the text of the commit that a change lands as keeps its signature", nil, judgeMessage},
	{"programs", made, "the programs compile for each platform, and read the examples", nil, judgePrograms},
	{"modules", made, "go.mod and go.sum hold what the code needs and no more", []string{"tools", "tools/golangci"}, judgeModules},
	{"sql", made, "the Go code of each store is the one of its queries", []string{"tools"}, judgeSQL},
	{"reference", made, "the pages of the commands are those of the program", nil, judgeReference},
	{"test", tests, "every test that needs no Docker and no GitHub, with the race detector", nil, judgeTests},
	{"faults", tests, "each fault of check/faults is refused by its test", nil, judgeFaults},
	{"vulnerabilities", "", "govulncheck: a known fault in what the programs call", []string{"tools"}, judgeVulnerabilities},
	{"workflow-safety", "", "zizmor: what a workflow gives to somebody who should not have it", nil, judgeSafety},
}

func usage() string {
	var b strings.Builder
	b.WriteString("usage: go tool check [lint|build|test|NAME]...\n       go tool check test [-run PATTERN] [PACKAGE]...\n\n")
	for _, c := range checks {
		group := c.group
		if group == "" {
			group = "-"
		}
		fmt.Fprintf(&b, "  %-16s %-6s %s\n", c.name, group, c.what)
	}
	b.WriteString("\nWith no name it runs each group. The second column is the group, and - is a check that runs by its name alone.\n" +
		"A call for some of the tests plants no fault.\n")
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
	var a asked
	for _, name := range args {
		if slices.Contains([]string{"-h", "-help", "--help", "help"}, name) {
			return asked{help: true}, nil
		}
		if !known(name) {
			return a, fmt.Errorf("there is no check %q", name)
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
	some := a.pattern != "" || len(a.packages) > 0 // of the tests, and the faults are for all of them
	a.checks = slices.DeleteFunc(slices.Clone(checks), func(c check) bool { return c.group != tests || some && c.name != tests })
	return a, nil
}

func known(name string) bool {
	return slices.ContainsFunc(checks, func(c check) bool { return name != "" && (c.name == name || c.group == name) })
}

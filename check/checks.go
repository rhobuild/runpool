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
	tools bool // it runs a program of tools/go.mod
	judge func(context.Context, *tree, asked) verdict
}

const (
	lint  = "lint"
	tests = "test"
)

// checks is every check that there is, in the order in which they are listed.
var checks = []check{
	{"format", lint, "each Go file has the form of gofmt", false, judgeFormat},
	{"vet", lint, "go vet, and that some build reads each Go file", false, judgeVet},
	{"staticcheck", lint, "staticcheck, with the rules of staticcheck.conf", true, judgeStaticcheck},
	{"modules", lint, "go.mod and go.sum hold what the code needs and no more", true, judgeModules},
	{"sql", lint, "the Go code of the store is the one of its queries", true, judgeSQL},
	{"reference", lint, "the pages of the commands are those of the program", false, judgeReference},
	{"build", lint, "the programs compile for each platform, and read the examples", false, judgeBuild},
	{"workflows", lint, "actionlint, with shellcheck in the commands", true, judgeWorkflows},
	{"scripts", lint, "shellcheck on each script", false, judgeScripts},
	{"test", tests, "every test that needs no Docker and no GitHub, with the race detector", false, judgeTests},
	{"vulnerabilities", "", "govulncheck: a known fault in what the programs call", true, judgeVulnerabilities},
}

func usage() string {
	var b strings.Builder
	b.WriteString("usage: go tool check [lint|test|NAME]... \n       go tool check test [-run PATTERN] [PACKAGE]...\n\n")
	for _, c := range checks {
		group := c.group
		if group == "" {
			group = "-"
		}
		fmt.Fprintf(&b, "  %-16s %-5s %s\n", c.name, group, c.what)
	}
	b.WriteString("\nWith no name it runs lint and test. The second column is the group, and - is a check that runs by its name alone.\n")
	return b.String()
}

// read turns the words of a call into what it asks for.
func read(args []string) (asked, error) {
	if len(args) == 0 {
		args = []string{lint, tests}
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
	a.checks = slices.DeleteFunc(slices.Clone(checks), func(c check) bool { return c.group != tests })
	return a, nil
}

func known(name string) bool {
	return slices.ContainsFunc(checks, func(c check) bool { return name != "" && (c.name == name || c.group == name) })
}

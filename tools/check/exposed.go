// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// exposure is a change that opens a workflow of closed to a stranger.
type exposure struct {
	rule     string // the one of zizmor that tells it
	what     string
	file     string // of closed
	old, new string
}

// closed has two workflows that nothing is wrong with. The first has the name of one
// that this tree has, so an answer in the settings that takes a rule off for the whole
// of that one lets its fault pass here too. The second is what publishes a release,
// which no workflow of this tree does.
var closed = map[string]string{
	"ci.yml": `name: ci
on: pull_request
permissions:
  contents: read
jobs:
  test:
    runs-on: ubuntu-24.04
    steps:
      - uses: actions/checkout@0123456789abcdef0123456789abcdef01234567 # v7.0.1
        with:
          persist-credentials: false
      - run: echo "$TITLE"
        env:
          TITLE: ${{ github.event.pull_request.title }}
`,
	"release.yml": `name: release
on:
  push:
    tags: [v1]
permissions:
  contents: read
cache-mode: none
jobs:
  build:
    runs-on: ubuntu-24.04
    steps:
      - uses: actions/setup-go@0123456789abcdef0123456789abcdef01234567 # v7.1.0
      - run: go run ./tools/build
`,
}

// exposed has one fault for each way in which a workflow is most often taken
// over: by what its token may do, by what stays on its disk, by what others
// may change under it, and by what a pull request brings.
var exposed = []exposure{
	{"excessive-permissions", "a token that may write everything", "ci.yml", "permissions:\n  contents: read", "permissions: write-all"},
	{"artipacked", "a credential that the checkout leaves on the disk", "ci.yml", "\n        with:\n          persist-credentials: false", ""},
	{"cache-poisoning", "a cache that a release trusts", "release.yml", "cache-mode: none\n", ""},
	{"unpinned-uses", "an action that is named by a tag and not by its commit", "ci.yml", "0123456789abcdef0123456789abcdef01234567 # v7.0.1", "v7"},
	{"template-injection", "the title of a pull request inside a script", "ci.yml", `"$TITLE"`, `"${{ github.event.pull_request.title }}"`},
	{"dangerous-triggers", "a change of a fork that runs with the token of this repository", "ci.yml", "on: pull_request", "on: pull_request_target"},
}

// unrefusedWorkflows gives the rules that let their fault pass, by the settings
// of this tree. Each workflow has a folder of its own, apart from the tree.
func (t *tree) unrefusedWorkflows(ctx context.Context, program string) ([]problem, error) {
	folder, err := os.MkdirTemp("", "runpool-check-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(folder) }() // what stays is in the temporary folder
	apart := &tree{root: folder}
	var names []string
	put := func(in, file, text string) {
		names = append(names, in+"/"+file)
		err = errors.Join(err, apart.write(in+"/"+file, text))
	}
	for file, text := range closed {
		put("closed", file, text)
	}
	for i, f := range exposed {
		if strings.Count(closed[f.file], f.old) != 1 {
			return nil, fmt.Errorf("the fault %q has no place of its own in %s", f.what, f.file)
		}
		put(fmt.Sprint(i), f.file, strings.Replace(closed[f.file], f.old, f.new, 1))
	}
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	found, err := apart.weaknesses(ctx, program, t.path(safety), names)
	if err != nil {
		return nil, err
	}
	return letIn(found), nil
}

// letIn gives the faults that nothing tells by their rule, and each rule that
// refuses a workflow with no fault: such a rule proves nothing of the others.
func letIn(found []weakness) (passed []problem) {
	told := map[string]bool{}
	for _, one := range found {
		in, _, _ := strings.Cut(one.problem().path, "/")
		told[in+" "+one.Ident] = true
		if in == "closed" {
			passed = append(passed, problem{path: safety, what: one.Ident + " refuses a workflow that has no fault: " + one.Desc})
		}
	}
	for i, f := range exposed {
		if !told[fmt.Sprintf("%d %s", i, f.rule)] {
			passed = append(passed, problem{path: safety, what: f.rule + " lets this pass: " + f.what})
		}
	}
	return passed
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// rules is the file with the rules of the code and the places that break one.
const rules = ".golangci.yml"

// excusesNothing is how golangci-lint begins to say it of an exception.
const excusesNothing = "Skipped 0 issues by rules: "

// linted is what golangci-lint says as JSON.
type linted struct {
	Issues []issue
	Report struct {
		Warnings []struct{ Tag, Text string }
		Error    string
	}
}

type issue struct {
	FromLinter, Text string
	Pos              struct {
		Filename string
		Line     int
	}
}

// judgeCode reads each Go file in some build of it, and then plants a fault for
// each rule, since a rule that was switched off by accident finds nothing too.
func judgeCode(ctx context.Context, t *tree, _ asked) verdict {
	v := verdict{unit: "files"}
	program, err := t.tool(ctx, "tools/golangci", "golangci-lint")
	if err != nil {
		v.err = err
		return v
	}
	builds, unread, err := t.builds(ctx)
	if err != nil {
		v.err = err
		return v
	}
	for _, name := range unread {
		v.add(problem{path: name, what: "no build of this tree reads it"})
	}
	var said []linted
	for _, b := range builds {
		one, err := t.golangci(ctx, t.path(b.module), b.env, program, b.folders...)
		if err != nil {
			v.err = err
			return v
		}
		for i := range one.Issues { // it names a file from its module
			at := &one.Issues[i].Pos
			at.Filename = path.Join(b.module, filepath.ToSlash(at.Filename))
		}
		v.read += b.files
		said = append(said, one)
	}
	found, left := t.refusals(said)
	v.add(found...)
	v.left = left
	passed, err := t.unrefused(ctx, program)
	v.add(passed...)
	v.err = err
	return v
}

// golangci runs golangci-lint with the rules of the tree over some folders. Two
// calls at once are safe, and by default the second one ends with an error.
func (t *tree) golangci(ctx context.Context, from string, env []string, program string, folders ...string) (linted, error) {
	args := []string{"run", "--config=" + t.path(rules), "--build-tags=" + tags, "--output.json.path=stdout", "--allow-parallel-runners"}
	o, err := t.start(ctx, from, slices.Concat(offline, env, []string{"LOG_LEVEL=error"}), program, slices.Concat(args, folders)...)
	if err != nil {
		return linted{}, err
	}
	var said linted
	wrong := json.NewDecoder(strings.NewReader(o.stdout)).Decode(&said)
	if o.code > 1 || wrong != nil || said.Report.Error != "" || o.code == 1 && len(said.Issues) == 0 {
		return linted{}, fmt.Errorf("golangci-lint ended with %d: %s", o.code, o.said())
	}
	return said, nil
}

// refusals gives what the rules refuse in any of the builds, the exceptions
// that excuse nothing in all of them, and what the linter says that it left.
func (t *tree) refusals(builds []linted) (found []problem, left []string) {
	idle, compiles := map[string]int{}, true
	for _, said := range builds {
		for _, i := range said.Issues {
			if i.FromLinter == "typecheck" {
				compiles = false
				found = append(found, t.uncompiled(i)...)
				continue
			}
			found = append(found, problem{path: filepath.ToSlash(i.Pos.Filename), line: i.Pos.Line, what: i.Text + " (" + i.FromLinter + ")"})
		}
		for _, w := range said.Report.Warnings {
			if exception, ok := strings.CutPrefix(w.Text, excusesNothing); ok {
				idle[exception]++
			} else if !slices.Contains(left, w.Text) {
				left = append(left, w.Text)
			}
		}
	}
	if !compiles { // no rule was asked then, so each exception is idle
		return found, left
	}
	for _, exception := range slices.Sorted(maps.Keys(idle)) {
		if idle[exception] == len(builds) {
			found = append(found, problem{path: rules, line: t.excused(exception), what: "it excuses nothing now, so delete it: " + exception})
		}
	}
	return found, left
}

// uncompiled gives the errors of a compiler. What the go command says of a
// package comes at the first line of it, with the places in the text.
func (t *tree) uncompiled(i issue) []problem {
	found := t.placesFrom(t.home(i.Pos.Filename), i.Text)
	if len(found) == 0 {
		first, rest, _ := strings.Cut(strings.TrimPrefix(i.Text, ": "), "\n")
		found = []problem{{path: filepath.ToSlash(i.Pos.Filename), line: i.Pos.Line, what: first,
			detail: strings.FieldsFunc(rest, func(r rune) bool { return r == '\n' })}}
	}
	for i := range found {
		found[i].compile = true
	}
	return found
}

var exceptionLine = regexp.MustCompile(`path: '([^']+)', linters: \[(\w+)\]`)

// excused finds the line of an exception that golangci-lint quotes, or 0.
func (t *tree) excused(exception string) int {
	body, err := os.ReadFile(t.path(rules))
	if err != nil {
		return 0
	}
	for number, line := range strings.Split(string(body), "\n") {
		if m := exceptionLine.FindStringSubmatch(line); m != nil &&
			strings.Contains(exception, strconv.Quote(m[1])) && strings.Contains(exception, strconv.Quote(m[2])) {
			return number + 1
		}
	}
	return 0
}

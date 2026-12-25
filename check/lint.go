// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/format"
	"go/scanner"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// judgeFormat reads every Go file, those that no build has among them.
func judgeFormat(_ context.Context, t *tree, _ asked) verdict {
	v := verdict{unit: "files"}
	for _, name := range t.with("", ".go") {
		source, err := os.ReadFile(t.path(name))
		if err != nil {
			return verdict{unit: v.unit, err: err}
		}
		v.read++
		formatted, err := format.Source(source)
		if wrong := (scanner.ErrorList)(nil); errors.As(err, &wrong) {
			v.problems = append(v.problems, problem{path: name, line: wrong[0].Pos.Line, what: wrong[0].Msg, compile: true})
		} else if err != nil {
			return verdict{unit: v.unit, err: fmt.Errorf("%s: %w", name, err)}
		} else if line := difference(source, formatted); line > 0 {
			v.problems = append(v.problems, problem{path: name, line: line, what: "it is not in the form of gofmt: run gofmt -w " + name})
		}
	}
	return v
}

// difference gives the first line in which two texts differ, or 0.
func difference(a, b []byte) int {
	if bytes.Equal(a, b) {
		return 0
	}
	first, second := bytes.Split(a, []byte("\n")), bytes.Split(b, []byte("\n"))
	for i := range min(len(first), len(second)) {
		if !bytes.Equal(first[i], second[i]) {
			return i + 1
		}
	}
	return min(len(first), len(second))
}

// tags are the build tags of this tree. A file that has another one is read by
// no build here, and judgeVet says so.
const tags = "github_observation"

// build is one system to analyze the tree for, with what only it has.
type build struct {
	env      []string
	packages []string
	files    int
}

// builds gives the analyses that together read every Go file: the whole tree
// for Linux, where Runpool runs, and then for another system the packages with
// a file that none before it reads. What no build reads comes back too.
func (t *tree) builds(ctx context.Context) ([]build, []string, error) {
	unread := map[string]bool{}
	for _, name := range t.with("", ".go") {
		unread[name] = true
	}
	var found []build
	for _, system := range []string{"linux", "darwin", "windows"} {
		b := build{env: []string{"GOOS=" + system, "GOARCH=amd64", "CGO_ENABLED=0"}}
		list, err := t.packages(ctx, b.env, "-tags="+tags, "./...")
		if err != nil {
			return nil, nil, err
		}
		for _, p := range list {
			before := b.files
			for _, file := range p.files() {
				if name, ok := t.relative(filepath.Join(p.Dir, file)); ok && unread[name] {
					delete(unread, name)
					b.files++
				}
			}
			if b.files > before {
				b.packages = append(b.packages, p.ImportPath)
			}
		}
		if len(b.packages) > 0 {
			found = append(found, b)
		}
	}
	var left []string
	for name := range unread {
		left = append(left, name)
	}
	slices.Sort(left)
	return found, left, nil
}

// analyze runs a program over each build.
func (t *tree) analyze(ctx context.Context, name string, args ...string) (verdict, []string) {
	v := verdict{unit: "files"}
	builds, unread, err := t.builds(ctx)
	if err != nil {
		v.err = err
		return v, nil
	}
	for _, b := range builds {
		one := t.lint(ctx, b.env, name, slices.Concat(args, []string{"-tags=" + tags}, b.packages)...)
		v.read += b.files
		v.add(one.problems...)
		v.left = append(v.left, one.left...)
		v.err = errors.Join(v.err, one.err)
	}
	return v, unread
}

func judgeVet(ctx context.Context, t *tree, _ asked) verdict {
	v, unread := t.analyze(ctx, "go", "vet")
	for _, name := range unread {
		v.problems = append(v.problems, problem{path: name, what: "no build of this tree reads it"})
	}
	return v
}

func judgeStaticcheck(ctx context.Context, t *tree, _ asked) verdict {
	program, err := t.tool(ctx, "staticcheck")
	if err != nil {
		return verdict{unit: "files", err: err}
	}
	v, _ := t.analyze(ctx, program)
	for i, p := range v.problems {
		v.problems[i].compile = strings.HasSuffix(p.what, "(compile)")
	}
	return v
}

// lint runs a program that names each problem at its place, and fails when it
// has one. It says 2 for a failure that names no place, and 3 for a program
// that passes and says something: it has left a part.
func (t *tree) lint(ctx context.Context, env []string, name string, args ...string) (v verdict) {
	o, err := t.start(ctx, t.root, slices.Concat(offline, env), name, args...)
	v.problems = t.places(o.stdout + "\n" + o.stderr)
	switch {
	case err != nil:
		v.err = err
	case o.code != 0 && (len(v.problems) == 0 || strings.Contains(o.stderr, "module lookup disabled")):
		v.problems = nil
		v.err = fmt.Errorf("%s ended with %d: %s", path.Base(filepath.ToSlash(name)), o.code, o.said())
	case o.code == 0 && len(v.problems) == 0 && o.said() != "":
		v.left = []string{o.said()}
	}
	return v
}

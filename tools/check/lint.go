// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"slices"
)

// tags are the build tags of this tree. A file that has another one is read by
// no build here, and judgeCode says so.
const tags = "github_observation"

// build is one system to analyze the tree for, with what only it has.
type build struct {
	module  string // its folder
	env     []string
	folders []string // of the packages, as ./FOLDER from the module
	files   int
}

// builds gives the analyses that together read every Go file: each module whole
// for Linux, where Runpool runs, and then for another system the packages with
// a file that none before it reads. What no build reads comes back too.
func (t *tree) builds(ctx context.Context) ([]build, []string, error) {
	unread := map[string]bool{}
	for _, name := range t.with("", ".go") {
		unread[name] = true
	}
	var found []build
	for _, system := range []string{"linux", "darwin", "windows"} {
		for _, module := range t.modules() {
			b := build{module: module, env: []string{"GOOS=" + system, "GOARCH=amd64", "CGO_ENABLED=0"}}
			list, err := t.packages(ctx, module, b.env, "-tags="+tags, "./...")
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
					folder, err := filepath.Rel(t.path(module), p.Dir)
					if err != nil {
						return nil, nil, err
					}
					b.folders = append(b.folders, "./"+filepath.ToSlash(folder))
				}
			}
			if len(b.folders) > 0 {
				found = append(found, b)
			}
		}
	}
	var left []string
	for name := range unread {
		left = append(left, name)
	}
	slices.Sort(left)
	return found, left, nil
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
	case o.code != 0 && len(v.problems) == 0:
		v.err = fmt.Errorf("%s ended with %d: %s", path.Base(filepath.ToSlash(name)), o.code, o.said())
	case o.code == 0 && len(v.problems) == 0 && o.said() != "":
		v.left = []string{o.said()}
	}
	return v
}

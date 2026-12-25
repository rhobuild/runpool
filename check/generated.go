// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// judgeSQL writes the code of the queries again, beside the tree, and compares.
// sqlc diff does less: it says nothing of a file whose queries are gone.
func judgeSQL(ctx context.Context, t *tree, _ asked) verdict {
	const (
		config = "sqlc.yaml"
		store  = "internal/store"
	)
	v := verdict{unit: "files"}
	program, err := t.tool(ctx, "sqlc")
	if err != nil {
		v.err = err
		return v
	}
	sources := slices.Concat([]string{config}, t.with(store+"/schema", ".sql"), t.with(store+"/query", ".sql"))
	return t.regenerated(sources, store+"/sqlitedb", ".go", "go tool -modfile=tools/go.mod sqlc generate",
		func(folder string) (output, error) { return t.start(ctx, folder, offline, program, "generate") })
}

// judgeReference writes the pages of the commands again and compares them.
func judgeReference(ctx context.Context, t *tree, _ asked) verdict {
	folder, err := os.MkdirTemp("", "runpool-check-")
	if err != nil {
		return verdict{err: err}
	}
	defer func() { _ = os.RemoveAll(folder) }() // what stays is in the temporary folder
	program := filepath.Join(folder, "gen.exe")
	if v := t.lint(ctx, nil, "go", "build", "-o", program, "./internal/command/gen"); v.code() != partial || len(v.left) > 0 {
		for i := range v.problems {
			v.problems[i].compile = true
		}
		v.unit = "files"
		return v
	}
	// The generator takes the folder of go.mod for the root of the tree.
	return t.regenerated([]string{"go.mod"}, "docs/reference/cli", ".md", "go generate ./internal/command/...",
		func(folder string) (output, error) { return t.start(ctx, folder, offline, program) })
}

// regenerated copies the sources to an empty folder, runs a generator there and
// compares what it wrote with the same folder of the tree, both ways.
func (t *tree) regenerated(sources []string, in, suffix, remedy string, generate func(string) (output, error)) verdict {
	v := verdict{unit: "files"}
	folder, err := os.MkdirTemp("", "runpool-check-")
	if err != nil {
		v.err = err
		return v
	}
	defer func() { _ = os.RemoveAll(folder) }() // what stays is in the temporary folder
	for _, name := range sources {
		source, err := os.ReadFile(t.path(name))
		if err == nil {
			err = os.MkdirAll(filepath.Join(folder, filepath.FromSlash(path.Dir(name))), 0o700)
		}
		if err == nil {
			err = os.WriteFile(filepath.Join(folder, filepath.FromSlash(name)), source, 0o600)
		}
		if err != nil {
			v.err = err
			return v
		}
	}
	o, err := generate(folder)
	if err != nil {
		v.err = err
		return v
	}
	if o.code != 0 {
		if v.problems = t.places(o.stdout + "\n" + o.stderr); len(v.problems) == 0 {
			v.err = errors.New("the generator failed: " + o.said())
		}
		return v
	}
	return t.compare(filepath.Join(folder, filepath.FromSlash(in)), in, suffix, remedy)
}

// compare judges the files of a folder of the tree against those that were made.
func (t *tree) compare(made, in, suffix, remedy string) verdict {
	v := verdict{unit: "files"}
	kept := t.with(in, suffix)
	for _, name := range kept {
		have, err := os.ReadFile(t.path(name))
		if err != nil {
			v.err = err
			return v
		}
		v.read++
		want, err := os.ReadFile(filepath.Join(made, path.Base(name)))
		if errors.Is(err, fs.ErrNotExist) {
			v.problems = append(v.problems, problem{path: name, what: "nothing generates it now: delete it"})
		} else if err != nil {
			v.err = err
			return v
		} else if line := difference(have, want); line > 0 {
			v.problems = append(v.problems, problem{path: name, line: line, what: "it is not what its generator writes: run " + remedy})
		}
	}
	entries, err := os.ReadDir(made)
	if err != nil {
		v.err = err
		return v
	}
	for _, entry := range entries {
		if name := in + "/" + entry.Name(); strings.HasSuffix(name, suffix) && !slices.Contains(kept, name) {
			v.problems = append(v.problems, problem{path: name, what: "it is generated and is not in the tree: run " + remedy})
		}
	}
	return v
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// store is one entry of sqlc.yaml: the folders of its tables and of its queries,
// and the one where sqlc writes. The suffix is of what sqlc writes there, so a
// file that a person wrote beside it has another.
type store struct{ schema, query, code, suffix string }

// stores are all of them. A test holds the list to sqlc.yaml.
var stores = []store{
	{"internal/store/schema", "internal/store/query", "internal/store/sqlitedb", ".go"},
}

// judgeSQL writes the code of the queries again, beside the tree, and compares.
// sqlc diff does less: it says nothing of a file whose queries are gone.
func judgeSQL(ctx context.Context, t *tree, _ asked) verdict { return t.judgeStores(ctx, stores) }

func (t *tree) judgeStores(ctx context.Context, list []store) verdict {
	program, err := t.tool(ctx, "tools", "sqlc")
	if err != nil {
		return verdict{unit: "files", err: err}
	}
	sources := []string{"sqlc.yaml"}
	var into []written
	for _, s := range list {
		sources = slices.Concat(sources, t.with(s.schema, ".sql"), t.with(s.query, ".sql"))
		into = append(into, written{s.code, s.suffix})
	}
	return t.regenerated(sources, into, "go tool -modfile=tools/go.mod sqlc generate",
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
	return t.regenerated([]string{"go.mod"}, []written{{"docs/reference/cli", ".md"}}, "go generate ./internal/command/...",
		func(folder string) (output, error) { return t.start(ctx, folder, offline, program) })
}

// written is a folder of the tree and the suffix of what a generator writes in it.
type written struct{ folder, suffix string }

// regenerated copies the sources to an empty folder, runs a generator there and
// compares what it wrote with the same folders of the tree, both ways.
func (t *tree) regenerated(sources []string, into []written, remedy string, generate func(string) (output, error)) verdict {
	v := verdict{unit: "files"}
	folder, remove, err := t.copyOf(sources)
	if err != nil {
		v.err = err
		return v
	}
	defer remove()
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
	for _, w := range into {
		one := t.compare(filepath.Join(folder, filepath.FromSlash(w.folder)), w.folder, w.suffix, remedy)
		v.read += one.read
		v.add(one.problems...)
		v.err = errors.Join(v.err, one.err)
	}
	return v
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

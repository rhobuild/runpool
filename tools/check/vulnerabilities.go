// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
)

// finding is what govulncheck says of one known fault. Its trace goes from the
// function at fault to the code of this tree that reaches it, and has only the
// module when nothing calls it.
type finding struct {
	OSV          string `json:"osv"`
	FixedVersion string `json:"fixed_version"`
	Trace        []struct {
		Module, Version, Package, Function, Receiver string
		Position                                     *struct {
			Filename string
			Line     int
		}
	}
}

// judgeVulnerabilities asks the database of Go, so it needs the network each
// time, and the answer changes with no change of the tree. That is why no group
// has it. In this form govulncheck ends with 0 also when it finds something.
func judgeVulnerabilities(ctx context.Context, t *tree, _ asked) verdict {
	v := verdict{unit: "packages"}
	program, err := t.tool(ctx, "tools/govulncheck", "govulncheck")
	if err != nil {
		v.err = err
		return v
	}
	linux := []string{"GOOS=linux"}
	for _, module := range t.modules() {
		list, err := t.packages(ctx, module, linux, "./...")
		if err != nil {
			v.err = err
			return v
		}
		var o output
		if v.err = repeated(ctx, func(ctx context.Context) error {
			var err error
			o, err = t.start(ctx, t.path(module), slices.Concat(offline, linux), program, "-format", "json", "./...")
			if err == nil && o.code != 0 {
				err = errors.New(o.said())
			}
			return err
		}); v.err != nil {
			return v
		}
		v.read += len(list)
		found, err := t.findings(module, o.stdout)
		v.add(found...)
		if v.err = err; err != nil {
			return v
		}
	}
	return v
}

// findings gives each fault whose function a module calls, once.
func (t *tree) findings(module, text string) (found []problem, err error) {
	told := map[string]bool{}
	for decoder := json.NewDecoder(strings.NewReader(text)); ; {
		var message struct{ Finding *finding }
		if err := decoder.Decode(&message); errors.Is(err, io.EOF) {
			return found, nil
		} else if err != nil {
			return found, fmt.Errorf("read what govulncheck says: %w", err)
		}
		f := message.Finding
		if f == nil || len(f.Trace) == 0 || f.Trace[0].Function == "" || told[f.OSV] {
			continue
		}
		told[f.OSV] = true
		at := f.Trace[0]
		fixed := "no version corrects it yet"
		if f.FixedVersion != "" {
			fixed = f.FixedVersion + " corrects it"
		}
		p := problem{path: file(module, "go.mod"), what: fmt.Sprintf("%s: %s %s has a known fault that this tree reaches, and %s",
			f.OSV, at.Module, at.Version, fixed)}
		for _, step := range slices.Backward(f.Trace) {
			name := step.Function
			if step.Receiver != "" {
				name = step.Receiver + "." + name
			}
			p.detail = append(p.detail, step.Package+"."+name)
		}
		if last := f.Trace[len(f.Trace)-1]; last.Position != nil {
			at := last.Position.Filename
			if !filepath.IsAbs(at) { // it is from its module
				at = filepath.Join(t.path(module), at)
			}
			if name, ok := t.relative(at); ok {
				p.path, p.line = name, last.Position.Line
			}
		}
		found = append(found, p)
	}
}

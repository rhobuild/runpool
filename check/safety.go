// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"
)

// zizmor is no module of Go: it is a package of Python with one program in it.
const (
	pins   = "tools/zizmor/requirements.txt" // its version, and the checksum of each of its files
	home   = "dist/zizmor"                   // where pip puts it, which git ignores
	safety = ".github/zizmor.yml"            // what it asks here
)

var pinned = regexp.MustCompile(`(?m)^zizmor==(\S+)`)

// judgeSafety asks what a workflow gives to somebody who should not have it.
// Then it plants the faults of exposed, so that a rule that is off is told.
func judgeSafety(ctx context.Context, t *tree, _ asked) verdict {
	v := verdict{unit: "files"}
	program, err := t.zizmor(ctx)
	if err != nil {
		v.err = err
		return v
	}
	names := append(t.workflows(), slices.DeleteFunc(slices.Clone(t.files), func(name string) bool {
		return !slices.Contains([]string{"action.yml", "action.yaml"}, path.Base(name)) && name != ".github/dependabot.yml"
	})...)
	found, err := t.weaknesses(ctx, program, t.path(safety), names)
	if err != nil {
		v.err = err
		return v
	}
	v.read = len(names)
	for _, one := range found {
		v.add(one.problem())
	}
	passed, err := t.unrefusedWorkflows(ctx, program)
	v.problems, v.err = append(v.problems, passed...), err
	return v
}

// zizmor gives the program, in the version of pins. When that is not here pip
// brings it, and refuses a file whose checksum is not in pins. The file has one
// program, which no Python runs, so the release of Python that it asks for, newer
// than the one of macOS, decides nothing.
func (t *tree) zizmor(ctx context.Context) (string, error) {
	text, err := os.ReadFile(t.path(pins))
	if err != nil {
		return "", err
	}
	version := pinned.FindSubmatch(text)
	if version == nil {
		return "", fmt.Errorf("%s has no version of zizmor", pins)
	}
	program, want := t.path(home+"/bin/zizmor"), "zizmor "+string(version[1])
	here := func() bool {
		o, err := t.start(ctx, t.root, nil, program, "--version")
		return err == nil && strings.TrimSpace(o.stdout) == want
	}
	if here() {
		return program, nil
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		return "", fmt.Errorf("install python3 with its pip, which brings %s: %w", want, err)
	}
	if err := repeated(ctx, func(ctx context.Context) error {
		_, err := t.run(ctx, nil, python, "-I", "-m", "pip", "install", "--quiet", "--no-input", "--disable-pip-version-check",
			"--upgrade", "--target", home, "--no-deps", "--only-binary=:all:", "--ignore-requires-python", "--require-hashes", "--requirement", pins)
		return err
	}); err != nil {
		return "", err
	}
	if !here() {
		return "", fmt.Errorf("pip ended well, and %s is not %s", home, want)
	}
	return program, nil
}

// weakness is what zizmor says of one, with each place that has a part in it.
type weakness struct {
	Ident, Desc, URL string
	Locations        []struct {
		Symbolic struct {
			Kind, Annotation string
			Key              struct {
				Local struct {
					Path string `json:"verbatim_path"`
				}
			}
		}
		Concrete struct {
			Location struct {
				Start struct{ Row int } `json:"start_point"`
			}
		}
	}
}

// problem is the weakness at its primary place, whose rows begin at 0.
func (w weakness) problem() problem {
	p := problem{path: safety, what: fmt.Sprintf("%s (%s)", w.Desc, w.Ident), detail: []string{w.URL}}
	for _, at := range w.Locations {
		if at.Symbolic.Kind == "Primary" {
			p.path, p.line = at.Symbolic.Key.Local.Path, at.Concrete.Location.Start.Row+1
			p.what = fmt.Sprintf("%s: %s (%s)", w.Desc, at.Symbolic.Annotation, w.Ident)
			break
		}
	}
	return p
}

// weaknesses asks zizmor of some files. It asks nothing of the network, so the
// answer changes only with the files and with pins. The persona pedantic is the
// one that refuses a wide permission in a workflow of one job too.
func (t *tree) weaknesses(ctx context.Context, program, settings string, names []string) (found []weakness, err error) {
	o, err := t.start(ctx, t.root, nil, program, append([]string{"--offline", "--persona=pedantic", "--strict-collection",
		"--config=" + settings, "--format=json-v1", "--no-progress", "--quiet", "--"}, names...)...)
	if err != nil {
		return nil, err
	}
	// From 11 on the code says how grave the gravest one is.
	if o.code != 0 && o.code < 11 {
		return nil, fmt.Errorf("zizmor ended with %d: %s", o.code, o.said())
	}
	if err := json.NewDecoder(strings.NewReader(o.stdout)).Decode(&found); err != nil {
		return nil, fmt.Errorf("read what zizmor says: %w", err)
	}
	if o.code != 0 && len(found) == 0 {
		return nil, fmt.Errorf("zizmor ended with %d and named nothing", o.code)
	}
	return found, nil
}

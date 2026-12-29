// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// tree is the repository that is judged.
type tree struct {
	root  string
	files []string // those of git, added or not, from the root with slashes
	set   []string // over the environment of the call, for all that it starts
	// patience is how long a program has to put away what it made, once the call ends.
	// With none it is killed at once, since most of them make nothing.
	patience time.Duration
	tells    func(line string) // takes what a suite says while it runs, for who waits; nil for nobody
	beside   io.Writer         // gets what a program writes too, as it comes; nil for nobody
}

// offline is what each program runs with, over the environment of the call: no
// setting of a person changes the verdict, and what was not downloaded before
// is an error and never a wait. A GOFLAGS with nothing in it would give way to
// the one that `go env -w` keeps, so it has a flag that is the default.
var offline = []string{"GOPROXY=off", "GOFLAGS=-mod=readonly", "GOWORK=off"}

func openTree(ctx context.Context) (*tree, error) {
	t := &tree{root: "."}
	mod, err := t.run(ctx, []string{"GOWORK=off"}, "go", "env", "GOMOD")
	if err != nil {
		return nil, err
	}
	file := strings.TrimSpace(mod.stdout)
	if filepath.Base(file) != "go.mod" {
		return nil, errors.New("this folder is in no module of Go")
	}
	t.root = filepath.Dir(file)
	list, err := t.run(ctx, nil, "git", "ls-files", "-coz", "--exclude-standard", "--deduplicate")
	if err != nil {
		return nil, err
	}
	for name := range strings.SplitSeq(strings.TrimRight(list.stdout, "\x00"), "\x00") {
		// A file that was deleted and not committed is still in the index.
		if _, err := os.Stat(t.path(name)); err == nil {
			t.files = append(t.files, name)
		}
	}
	return t, nil
}

// over gives the same tree, whose programs all run with some variables more.
func (t *tree) over(set ...string) *tree {
	other := *t
	other.set = slices.Concat(t.set, set)
	return &other
}

func (t *tree) path(name string) string { return filepath.Join(t.root, filepath.FromSlash(name)) }

// with gives the files below a folder that have a suffix.
func (t *tree) with(folder, suffix string) []string {
	return slices.DeleteFunc(slices.Clone(t.files), func(name string) bool {
		return !strings.HasSuffix(name, suffix) || folder != "" && !strings.HasPrefix(name, folder+"/")
	})
}

// modules gives the folders of the modules that have code here, that of the product
// first. The go command does not go into another module, so each is read by itself.
func (t *tree) modules() []string {
	found := []string{"."}
	for _, name := range t.with("", "/go.mod") {
		if folder := path.Dir(name); len(t.with(folder, ".go")) > 0 {
			found = append(found, folder)
		}
	}
	return found
}

// home gives the folder of the module that has a file or a folder.
func (t *tree) home(name string) string {
	home := "."
	for _, module := range t.modules()[1:] {
		if strings.HasPrefix(name+"/", module+"/") {
			home = module
		}
	}
	return home
}

// output is what a program said and how it ended.
type output struct {
	stdout, stderr string
	code           int
}

// said is what a program said in its error, for a verdict that quotes it.
func (o output) said() string {
	text := strings.TrimSpace(o.stderr)
	if text == "" {
		text = strings.TrimSpace(o.stdout)
	}
	if all := strings.Split(text, "\n"); len(all) > lines {
		text = strings.Join(all[len(all)-lines:], "\n")
	}
	return text
}

// start runs a program from the root, or from the folder given, and waits for
// it. The error says that it did not start or did not end: its own code is in
// what it gives. When the context ends, all that the program started ends too.
func (t *tree) start(ctx context.Context, folder string, env []string, name string, args ...string) (output, error) {
	command := exec.CommandContext(ctx, name, args...)
	command.Dir = folder
	command.Env = slices.Concat(slices.DeleteFunc(os.Environ(), func(set string) bool {
		return strings.HasPrefix(set, "RUNPOOL_") // it opens the tests that need a host
	}), t.set, env)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if t.beside != nil {
		command.Stdout = io.MultiWriter(&stdout, t.beside)
	}
	command.WaitDelay = t.patience + 5*time.Second
	ended := endWhole(command, t.patience)
	err := command.Run()
	ended()
	o := output{stdout.String(), stderr.String(), command.ProcessState.ExitCode()}
	if cause := context.Cause(ctx); cause != nil {
		return o, fmt.Errorf("%w while %s ran", cause, filepath.Base(name))
	}
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) {
		return o, nil
	}
	return o, err
}

// run starts a program that has to end with 0.
func (t *tree) run(ctx context.Context, env []string, name string, args ...string) (output, error) {
	o, err := t.start(ctx, t.root, env, name, args...)
	if err == nil && o.code != 0 {
		err = fmt.Errorf("%s %s ended with %d: %s", filepath.Base(name), strings.Join(args, " "), o.code, o.said())
	}
	return o, err
}

// tool gives the program with that name of a module of tools. It is asked for and
// then started by its path, because go tool would build it for the system that
// is judged and not for this one.
func (t *tree) tool(ctx context.Context, module, name string) (string, error) {
	o, err := t.run(ctx, offline, "go", "tool", "-modfile="+module+"/go.mod", "-n", name)
	return strings.TrimSpace(o.stdout), err
}

// goPackage is what go list says of a package.
type goPackage struct {
	ImportPath, Dir                              string
	GoFiles, CgoFiles, TestGoFiles, XTestGoFiles []string
}

func (p goPackage) files() []string {
	return slices.Concat(p.GoFiles, p.CgoFiles, p.TestGoFiles, p.XTestGoFiles)
}

// packages lists the packages of a module, as a build with this environment and these
// flags sees them. One that does not compile is in the list too.
func (t *tree) packages(ctx context.Context, module string, env []string, args ...string) ([]goPackage, error) {
	args = append([]string{"-C", t.path(module), "list", "-e", "-json=ImportPath,Dir,GoFiles,CgoFiles,TestGoFiles,XTestGoFiles"}, args...)
	o, err := t.run(ctx, slices.Concat(offline, env), "go", args...)
	if err != nil {
		return nil, err
	}
	var list []goPackage
	for decoder := json.NewDecoder(strings.NewReader(o.stdout)); ; {
		var p goPackage
		if err := decoder.Decode(&p); errors.Is(err, io.EOF) {
			return list, nil
		} else if err != nil {
			return nil, fmt.Errorf("read go list: %w", err)
		}
		list = append(list, p)
	}
}

// relative gives a path from the root, with slashes, and false for a file that
// is not in the tree.
func (t *tree) relative(name string) (string, bool) {
	if !filepath.IsAbs(name) {
		name = filepath.Join(t.root, name)
	}
	inside, err := filepath.Rel(t.root, name)
	inside = filepath.ToSlash(inside)
	return inside, err == nil && inside != ".." && !strings.HasPrefix(inside, "../")
}

// copyOf puts files of the tree in a folder of its own, by the same names, for a
// program that writes beside what it reads.
func (t *tree) copyOf(names []string) (folder string, remove func(), err error) {
	folder, err = os.MkdirTemp("", "runpool-check-")
	if err != nil {
		return "", nil, err
	}
	remove = func() { _ = os.RemoveAll(folder) } // what stays is in the temporary folder
	copied := &tree{root: folder}
	for _, name := range names {
		body, err := os.ReadFile(t.path(name))
		if err == nil {
			err = copied.write(name, string(body))
		}
		if err != nil {
			remove()
			return "", nil, err
		}
	}
	return folder, remove, nil
}

// write puts a file in a tree of the check's own, which nobody else reads.
func (t *tree) write(name, text string) error {
	if err := os.MkdirAll(filepath.Dir(t.path(name)), 0o700); err != nil {
		return err
	}
	return os.WriteFile(t.path(name), []byte(text), 0o600) //nolint:forbidigo // no reader can find half of it
}

// told is the form in which compilers and linters name a place.
var told = regexp.MustCompile(`^(.+?):(\d+):(?:\d+:)? (.+)$`)

// places reads the lines that name a place of the tree. What follows one, to
// the next, is its detail.
func (t *tree) places(text string) []problem { return t.placesFrom(".", text) }

// placesFrom reads what a program said that ran in a module, and names files from there.
func (t *tree) placesFrom(module, text string) (found []problem) {
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if m := told.FindStringSubmatch(line); m != nil {
			at := m[1]
			if !filepath.IsAbs(at) {
				at = filepath.Join(t.path(module), at)
			}
			if name, ok := t.relative(at); ok && slices.Contains(t.files, name) {
				number, _ := strconv.Atoi(m[2]) //nolint:errcheck // the pattern takes digits alone
				found = append(found, problem{path: name, line: number, what: m[3]})
				continue
			}
		}
		if len(found) > 0 && strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "# ") {
			last := &found[len(found)-1]
			last.detail = append(last.detail, line)
		}
	}
	return found
}

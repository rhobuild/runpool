// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A download is the one thing that is tried again, because the network fails
// and says nothing about the tree. Each try has a limit of its own.
const (
	tries    = 3
	tryLimit = 90 * time.Second
	pause    = 3 * time.Second
)

// again calls what needs the network until it answers.
func again(ctx context.Context, one func(context.Context) error) error {
	var err error
	for try := range tries {
		if try > 0 {
			select {
			case <-ctx.Done():
				return context.Cause(ctx)
			case <-time.After(pause * time.Duration(try)):
			}
		}
		limited, cancel := context.WithTimeoutCause(ctx, tryLimit, fmt.Errorf("the limit of %s ended", tryLimit))
		err = one(limited)
		cancel()
		if err == nil || ctx.Err() != nil {
			return err
		}
	}
	return fmt.Errorf("after %d tries: %w", tries, err)
}

// download brings the modules before any check begins, so that no check waits
// for the network, and none takes a module that is missing for a fault of the
// code. A sum that does not match is a fault, and so is a line that go cannot
// read: no second try changes them.
// go mod download also writes in go.mod and go.sum what it thinks that they
// lack, so it gets a copy of the two: a check changes nothing of the tree.
func (t *tree) download(ctx context.Context, modules []string) verdict {
	v := verdict{unit: "modules"}
	for _, module := range modules {
		copied, remove, err := t.copyOf(slices.DeleteFunc([]string{file(module, "go.mod"), file(module, "go.sum")},
			func(name string) bool { return !slices.Contains(t.files, name) }))
		if err != nil {
			v.err = err
			return v
		}
		defer remove()
		var o output
		var wrong []problem
		err = again(ctx, func(ctx context.Context) error {
			var err error
			o, err = t.start(ctx, t.path(module), []string{"GOWORK=off", "GOFLAGS=-mod=readonly"}, "go", "mod", "download",
				"-modfile="+filepath.Join(copied, module, "go.mod"))
			wrong = t.places(strings.ReplaceAll(o.stderr, copied+string(filepath.Separator), ""))
			if err == nil && o.code != 0 && len(wrong) == 0 && !strings.Contains(o.stderr, "SECURITY ERROR") {
				err = errors.New(o.said())
			}
			return err
		})
		switch {
		case err != nil:
			v.err = err
			return v
		case o.code != 0 && len(wrong) > 0:
			v.add(wrong...)
		case o.code != 0:
			v.problems = append(v.problems, problem{path: file(module, "go.sum"), what: "a module is not the one of its sum",
				detail: strings.Split(o.said(), "\n")})
		}
		v.read++
	}
	return v
}

func file(module, name string) string {
	if module == "." {
		return name
	}
	return module + "/" + name
}

// hunk is the head of a change in a unified diff, and header that of a file.
var (
	header = regexp.MustCompile(`^diff current/(\S+) tidy/`)
	hunk   = regexp.MustCompile(`^@@ -(\d+)`)
)

func judgeModules(ctx context.Context, t *tree, ask asked) verdict {
	v := verdict{unit: "modules"}
	for _, module := range ask.modules() {
		var o output
		// It asks for the modules of the tests of each dependency too, which
		// `go mod download` leaves out.
		err := again(ctx, func(ctx context.Context) error {
			var err error
			o, err = t.start(ctx, t.path(module), []string{"GOWORK=off", "GOFLAGS=-mod=readonly"}, "go", "mod", "tidy", "-diff")
			if err == nil && o.code != 0 && !header.MatchString(o.stdout) {
				err = errors.New(o.said())
			}
			return err
		})
		if err != nil {
			v.err = err
			return v
		}
		v.problems = append(v.problems, untidy(module, o.stdout)...)
		v.read++
	}
	return v
}

// untidy reads what go mod tidy would change, one problem for each file, at the
// first line that would change. A diff begins some lines before it.
func untidy(module, diff string) (found []problem) {
	at := 0 // the line of the file that the next one of the diff is
	for line := range strings.Lines(strings.TrimSpace(diff)) {
		line = strings.TrimRight(line, "\n")
		if m := header.FindStringSubmatch(line); m != nil {
			command := "go mod tidy"
			if module != "." {
				command = "go -C " + module + " mod tidy"
			}
			found, at = append(found, problem{path: file(module, m[1]), what: "it is not tidy: run " + command}), 0
		}
		if len(found) == 0 {
			continue
		}
		last := &found[len(found)-1]
		if m := hunk.FindStringSubmatch(line); m != nil {
			at, _ = strconv.Atoi(m[1]) // the pattern takes digits alone
		} else if strings.HasPrefix(line, " ") {
			at++
		} else if at > 0 && last.line == 0 {
			last.line = at
		}
		last.detail = append(last.detail, line)
	}
	return found
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// testLimit ends a package whose test hangs. It is under the limit of the call,
// so that the report still names the test.
const testLimit = 4 * time.Minute

// raced are the flags that a package is compiled with, to be tested. The driver
// of SQLite is C translated to Go, which the race detector makes up to five
// times slower: it is compiled without, and the job `sqlite` tests
// the store with the detector in the driver too. The package that joins it to Go
// has the detector, since it uses sync.Map: the linker keeps one copy of what
// several packages compile, and one without the detector tells races that are none.
// So has the one of its files, vfs, which makes locks in the memory of Go. Since Go
// 1.27 a package without the detector gets a small object with no word to it, and who
// takes the lock is then told as a race with whoever wrote there before.
var raced = []string{
	"-race", "-gcflags=modernc.org/...=-race=false", "-gcflags=modernc.org/sqlite=",
	"-gcflags=modernc.org/sqlite/vfs=",
}

// nowhere is where the tests find Docker, so that one that needs it fails on a
// computer that has it as on one that has not.
var nowhere = []string{"DOCKER_HOST=unix:///nowhere/docker.sock"}

// aDocker is what the folders need that judgeDocker runs. One more line of waiting
// that has it is one more suite there.
const aDocker = "a Docker host"

// waiting are the folders whose tests need what no computer has by itself. They
// skip here, and that is said: another command runs them and lets none skip.
var waiting = map[string]string{
	"internal/legacy/test/contract/capsule": aDocker,
	"internal/legacy/test/contract/docker":  aDocker,
	contract:                                "GitHub and a Docker host",
	contract + "/runner":                    aDocker,
	"internal/legacy/test/contract/sqlite":  "a disk of a host",
	endToEnd:                                "GitHub and a Docker host",
	"test/contract/engine":                  aDocker,
	capsules:                                "the image of version 2 and a Docker host",
	answers:                                 "GitHub",
	realJobs:                                "GitHub, the image of version 2 and a Docker host",
}

// where is what the tests of a call run with.
type where struct {
	flags       []string          // that a package is compiled with
	environment []string          // over the one of the call, in the build too
	waiting     map[string]string // the folders whose tests may skip, with what they need
	whole       time.Duration     // the limit of the tests of a package
	live        bool              // each line of a test is told as it comes: they wait for somebody outside
}

// anywhere is any computer, with no Docker and no GitHub.
var anywhere = where{flags: raced, environment: nowhere, waiting: waiting, whole: testLimit}

// place is where a test is written.
type place struct {
	path string
	line int
}

// suite is a package to test, with the tests that its files hold.
type suite struct {
	folder string // from the root
	tests  map[string]place
}

// judgeTests runs what needs no more than a computer.
func judgeTests(ctx context.Context, t *tree, ask asked) verdict {
	return t.tested(ctx, ask, anywhere)
}

// tested runs the tests once and shuffled, and reads what go test says of each.
func (t *tree) tested(ctx context.Context, ask asked, w where) verdict {
	v := verdict{unit: "tests"}
	suites, err := t.suites(ctx, ask.packages, w)
	if err != nil {
		v.err = err
		return v
	}
	if len(suites) == 0 {
		return v // go test with no package takes the one of the folder
	}
	args := slices.Concat([]string{"test", "-json", "-fullpath", "-vet=off"}, w.flags,
		[]string{"-shuffle=on", "-count=1", "-timeout=" + w.whole.String()})
	if ask.pattern != "" {
		args = append(args, "-run="+ask.pattern)
	}
	args = slices.AppendSeq(args, maps.Keys(suites))
	runs := *t
	if w.live && t.tells != nil {
		runs.beside = &live{tells: t.tells}
	}
	o, err := runs.start(ctx, t.root, slices.Concat(offline, w.environment), "go", args...)
	s, readError := readStream(o.stdout)
	v = s.judge(t, suites, w.waiting, ask.pattern, err != nil)
	v.err = errors.Join(err, readError)
	switch {
	case v.err != nil:
		if names := s.running(); len(names) > 0 {
			v.err = fmt.Errorf("%w, and these had not ended: %s", v.err, strings.Join(names, ", "))
		}
	case strings.Contains(o.stderr, "-race requires cgo") || s.lacksCompiler():
		v.problems, v.left = nil, nil // no test began
		v.err = fmt.Errorf("the race detector needs a C compiler, such as the package gcc: %s", strings.TrimSpace(o.stderr+s.builds["runtime/cgo"]))
	case o.code != 0 && len(v.problems) == 0:
		v.left = nil // it did not begin, and the error says why
		v.err = fmt.Errorf("go test ended with %d: %s", o.code, o.said())
	}
	return v
}

// suites gives the packages of a call by their import path, with the tests that
// are in them where they run: a tag brings some files and hides others. Of the
// flags it takes that one alone, since go test says better what -race lacks.
func (t *tree) suites(ctx context.Context, patterns []string, w where) (map[string]suite, error) {
	args := slices.DeleteFunc(slices.Clone(w.flags), func(flag string) bool { return !strings.HasPrefix(flag, "-tags=") })
	args = append(args, "--")
	for _, pattern := range patterns {
		if strings.HasPrefix(pattern, ".") { // it is from the folder of the call
			whole, err := filepath.Abs(pattern)
			if err != nil {
				return nil, err
			}
			pattern = whole
		}
		args = append(args, pattern)
	}
	if len(patterns) == 0 {
		args = append(args, "./...")
	}
	list, err := t.packages(ctx, w.environment, args...)
	if err != nil {
		return nil, err
	}
	found := map[string]suite{}
	for _, p := range list {
		if p.Dir == "" {
			return nil, fmt.Errorf("there is no package %s", p.ImportPath)
		}
		inside, _ := t.relative(p.Dir)
		s := suite{folder: inside, tests: map[string]place{}}
		for _, file := range slices.Concat(p.TestGoFiles, p.XTestGoFiles) {
			if err := s.read(path.Join(inside, file), filepath.Join(p.Dir, file)); err != nil {
				return nil, err
			}
		}
		found[p.ImportPath] = s
	}
	return found, nil
}

// read takes the names of the tests from a file. One that does not parse is
// told by go test, so here it only has fewer names.
func (s suite) read(name, file string) error {
	set := token.NewFileSet()
	parsed, err := parser.ParseFile(set, file, nil, parser.SkipObjectResolution)
	if parsed == nil {
		return err
	}
	for _, declared := range parsed.Decls {
		function, ok := declared.(*ast.FuncDecl)
		if ok && function.Recv == nil && (isTest(function.Name.Name, "Test") || isTest(function.Name.Name, "Fuzz")) &&
			function.Name.Name != "TestMain" {
			s.tests[function.Name.Name] = place{name, set.Position(function.Pos()).Line}
		}
	}
	return nil
}

// isTest is the rule by which go test takes a function for a test.
func isTest(name, prefix string) bool {
	rest, ok := strings.CutPrefix(name, prefix)
	first, _ := utf8.DecodeRuneInString(rest)
	return ok && (rest == "" || !unicode.IsLower(first))
}

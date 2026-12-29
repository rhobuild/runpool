// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// event is one line of go test -json (go doc test2json, and go help buildjson).
type event struct {
	Action, Package, Test, Output, OutputType string
	ImportPath, FailedBuild                   string
}

// test is what the stream says of one test, or of a package when it has no name.
type test struct {
	pack, name string
	state      string // run, pause, pass, fail or skip
	said       []event
	build      string // the build that failed, of a package
}

// stream is what go test said, in the order in which it said it.
type stream struct {
	order  []*test
	tests  map[string]*test
	builds map[string]string
}

// ended is the frame in which a test says how it ended. go test holds back the
// event of a test that ran beside others, and loses it when its package dies.
var ended = regexp.MustCompile(`^\s*--- (PASS|FAIL|SKIP): (\S+) `)

func readStream(text string) (*stream, error) {
	s := &stream{tests: map[string]*test{}, builds: map[string]string{}}
	for decoder := json.NewDecoder(strings.NewReader(text)); ; {
		var e event
		switch err := decoder.Decode(&e); {
		case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF): // cut by a limit, which is told apart
			return s, nil
		case err != nil:
			return s, fmt.Errorf("read what go test says: %w", err)
		}
		s.take(e)
	}
}

func (s *stream) take(e event) {
	if e.Action == "build-output" {
		s.builds[e.ImportPath] += e.Output
		return
	}
	if e.Package == "" {
		return // the end of a build
	}
	one := s.of(e.Package, e.Test)
	switch e.Action {
	case "run", "cont":
		one.state = "run"
	case "pause", "pass", "fail", "skip":
		one.state = e.Action
		one.build = e.FailedBuild
	case "output":
		one.said = append(one.said, e)
		if m := ended.FindStringSubmatch(e.Output); m != nil && e.OutputType == "frame" {
			s.of(e.Package, m[2]).state = strings.ToLower(m[1])
		}
	}
}

func (s *stream) of(pack, name string) *test {
	key := pack + " " + name
	if s.tests[key] == nil {
		s.tests[key] = &test{pack: pack, name: name}
		s.order = append(s.order, s.tests[key])
	}
	return s.tests[key]
}

// below gives the tests that a test ran.
func (s *stream) below(parent *test) (found []*test) {
	for _, one := range s.order {
		if one.pack == parent.pack && strings.HasPrefix(one.name, parent.name+"/") {
			found = append(found, one)
		}
	}
	return found
}

// running names the tests that began and did not end.
func (s *stream) running() (names []string) {
	for _, one := range s.order {
		if s.hung(one) {
			names = append(names, one.pack+" "+one.name)
		}
	}
	return names
}

// hung says that a test was running at the end, and none that it ran was.
func (s *stream) hung(one *test) bool {
	return one.name != "" && one.state == "run" &&
		!slices.ContainsFunc(s.below(one), func(child *test) bool { return child.state == "run" })
}

// judge reads the stream against the tests that the files hold: all of them, or
// those of a pattern. The tests of the folders that wait may skip, and no other.
// In a call that was cut, a test that had not ended is no fault of the tree, and
// the caller names it.
func (s *stream) judge(t *tree, suites map[string]suite, waiting map[string]string, pattern string, cut bool) verdict {
	v := verdict{unit: "tests"}
	for _, one := range s.order {
		in := suites[one.pack]
		if one.name == "" {
			if one.state == "fail" && one.build != "" {
				v.add(s.broken(t, one, in)...)
			} else if one.state == "fail" && !cut && !s.blamed(one.pack) {
				v.add(problem{path: in.folder, what: "the package failed, and no test of it did", detail: text(one.said)})
			}
			continue
		}
		top := !strings.Contains(one.name, "/")
		switch {
		case one.state == "fail":
			v.add(s.failures(t, one, in)...)
		case s.hung(one) && !cut:
			what := crash(slices.Concat(one.said, s.of(one.pack, "").said))
			v.add(s.at(t, one, in, cmp.Or(what, "the program of its package ended while it ran")))
		case one.state == "skip":
			if waiting[in.folder] == "" {
				v.left = append(v.left, fmt.Sprintf("%s was skipped: %s", s.named(one, in), reason(one)))
			}
		}
		if top && (one.state == "pass" || one.state == "fail") {
			v.read++
		}
	}
	if !s.reached(pattern) {
		v.read = 0
	}
	if pattern == "" && !cut {
		v.left = append(v.left, s.unread(suites)...)
	}
	v.waits = s.waits(suites, waiting)
	return v
}

// reached says that a test ran at the depth of the pattern. go test runs TestA
// for TestA/b, and passes also when TestA has no b.
func (s *stream) reached(pattern string) bool {
	depth := strings.Count(pattern, "/")
	for one := range strings.SplitSeq(pattern, "|") { // each side of it has a depth of its own
		depth = min(depth, strings.Count(one, "/"))
	}
	return slices.ContainsFunc(s.order, func(one *test) bool { return strings.Count(one.name, "/") >= depth })
}

// lacksCompiler says that a package did not build for want of what is C in Go
// itself, which is no fault of the tree.
func (s *stream) lacksCompiler() bool {
	return slices.ContainsFunc(s.order, func(one *test) bool { return one.build == "runtime/cgo" })
}

// broken gives what the compiler said of a package.
func (s *stream) broken(t *tree, one *test, in suite) []problem {
	found := t.placesFrom(t.home(in.folder), s.builds[one.build])
	for i := range found {
		found[i].compile = true
	}
	if len(found) == 0 {
		found = []problem{{path: in.folder, what: "its tests do not build", detail: strings.Split(s.builds[one.build], "\n")}}
	}
	return found
}

// blamed says that a failure of the package has a test to its name.
func (s *stream) blamed(pack string) bool {
	return slices.ContainsFunc(s.order, func(one *test) bool {
		return one.pack == pack && one.name != "" && (one.state == "fail" || one.state == "run")
	})
}

// failures gives each error of a test, at the line that told it, and a panic or
// a race beside them. What else the test said goes with the last of them. One
// that has none of its own, and no test below it that failed, is told where it
// is written.
func (s *stream) failures(t *tree, one *test, in suite) (found []problem) {
	var others []string
	placed := false // the error that is being read has a place of the tree
	for _, e := range one.said {
		line := strings.TrimRight(e.Output, "\n")
		if e.OutputType == "error" {
			at := t.places(strings.TrimSpace(line))
			for i := range at {
				at[i].what = one.name + ": " + at[i].what
			}
			found, placed = append(found, at...), len(at) > 0
		}
		switch {
		case e.OutputType == "error" && placed || e.OutputType == "frame":
		case e.OutputType == "error-continue" && placed:
			found[len(found)-1].detail = append(found[len(found)-1].detail, line)
		default:
			others = append(others, line)
		}
	}
	if what := crash(one.said); what != "" {
		return append(found, s.at(t, one, in, what))
	}
	if len(found) > 0 {
		found[len(found)-1].detail = append(found[len(found)-1].detail, others...)
	} else if !slices.ContainsFunc(s.below(one), func(child *test) bool { return child.state == "fail" }) {
		found = []problem{s.at(t, one, in, "it failed")}
	}
	return found
}

// crash gives the panic or the race that a test or a package printed.
func crash(said []event) string {
	for _, e := range said {
		if strings.HasPrefix(e.Output, "WARNING: DATA RACE") {
			return "a data race"
		}
		if m := panicked.FindStringSubmatch(e.Output); m != nil {
			return m[1]
		}
	}
	return ""
}

var (
	panicked = regexp.MustCompile(`^((?:panic|fatal error): .+)`)
	frame    = regexp.MustCompile(`^\s+(\S.*\.go):(\d+)(?: \+0x[0-9a-f]+)?\s*$`) // a log has words after its place
)

// at places what a test says at the first frame of this tree that it prints,
// and at the line where it is written when it prints none.
func (s *stream) at(t *tree, one *test, in suite, what string) problem {
	top, _, _ := strings.Cut(one.name, "/")
	p := problem{path: in.folder, what: one.name + ": " + what, detail: text(one.said)}
	if written := in.tests[top]; written.line > 0 {
		p.path, p.line = written.path, written.line
	}
	for _, e := range one.said {
		if m := frame.FindStringSubmatch(e.Output); m != nil {
			if name, ok := t.relative(m[1]); ok && slices.Contains(t.files, name) {
				p.path = name
				p.line, _ = strconv.Atoi(m[2]) //nolint:errcheck // the pattern takes digits alone
				break
			}
		}
	}
	return p
}

func (s *stream) named(one *test, in suite) string {
	top, _, _ := strings.Cut(one.name, "/")
	if written := in.tests[top]; written.line > 0 {
		return fmt.Sprintf("%s:%d: %s", written.path, written.line, one.name)
	}
	return in.folder + ": " + one.name
}

// reason is the last thing that a test said before it was skipped, without the
// place that go test puts before it.
func reason(one *test) string {
	for _, e := range slices.Backward(one.said) {
		said := strings.TrimSpace(e.Output)
		if e.OutputType == "frame" || said == "" {
			continue
		}
		if m := told.FindStringSubmatch(said); m != nil {
			return m[3]
		}
		return said
	}
	return "it gives no reason"
}

// unread names the tests that the files hold and the stream has not. Those of a
// package that does not build are told by that fault.
func (s *stream) unread(suites map[string]suite) (left []string) {
	for _, pack := range slices.Sorted(maps.Keys(suites)) {
		if s.of(pack, "").build != "" {
			continue
		}
		var names []string
		for _, name := range slices.Sorted(maps.Keys(suites[pack].tests)) {
			if one := s.tests[pack+" "+name]; one == nil || one.state == "pause" {
				names = append(names, name)
			}
		}
		if len(names) > 0 {
			left = append(left, fmt.Sprintf("%s: %d tests never ran: %s", suites[pack].folder, len(names), strings.Join(names, ", ")))
		}
	}
	return left
}

// waits counts the tests of the folders that another command runs.
func (s *stream) waits(suites map[string]suite, waiting map[string]string) (told []string) {
	count := map[string]int{}
	for _, one := range s.order {
		if folder := suites[one.pack].folder; one.state == "skip" && one.name != "" && waiting[folder] != "" {
			count[folder]++
		}
	}
	for _, folder := range slices.Sorted(maps.Keys(count)) {
		told = append(told, fmt.Sprintf("%d tests of %s, which need %s", count[folder], folder, waiting[folder]))
	}
	return told
}

func text(events []event) (said []string) {
	for _, e := range events {
		if e.OutputType != "frame" {
			said = append(said, strings.TrimRight(e.Output, "\n"))
		}
	}
	return said
}

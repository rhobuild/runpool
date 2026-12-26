// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// plant writes a tree of files, by their names.
func plant(t *testing.T, files map[string]string) *tree {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir()) // the go command names files by the real path
	if err != nil {
		t.Fatal(err)
	}
	planted := &tree{root: root}
	for name, text := range files {
		file := planted.path(name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		planted.files = append(planted.files, name)
	}
	slices.Sort(planted.files)
	return planted
}

// shown gives the problems as a person reads them.
func shown(problems []problem) (lines []string) {
	r := newReport(&strings.Builder{}, false, callLimit)
	for _, p := range problems {
		r.problem("", p)
	}
	for line := range strings.Lines(r.out.(*strings.Builder).String()) {
		if !strings.HasPrefix(line, "      | ") {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	return lines
}

func same(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got\n\t%s\nwant\n\t%s", strings.Join(got, "\n\t"), strings.Join(want, "\n\t"))
	}
}

func TestACodeSaysWhatWasJudged(t *testing.T) {
	failed := errors.New("no answer")
	for _, test := range []struct {
		name string
		v    verdict
		want code
	}{
		{"it read some and found nothing", verdict{read: 1}, holds},
		{"it read nothing", verdict{}, partial},
		{"it left a part", verdict{read: 1, left: []string{"a"}}, partial},
		{"another call judges a part", verdict{read: 1, waits: []string{"a"}}, holds},
		{"another call judges all of it", verdict{waits: []string{"a"}}, holds},
		{"it could not judge", verdict{read: 1, left: []string{"a"}, err: failed}, stopped},
		{"it found something before it failed", verdict{problems: []problem{{}}, err: failed}, broken},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.v.code(); got != test.want {
				t.Errorf("got %d, want %d", got, test.want)
			}
		})
	}
}

func TestACallNamesItsChecks(t *testing.T) {
	names := func(a asked) (names []string) {
		for _, c := range a.checks {
			names = append(names, c.name)
		}
		return names
	}
	all, err := read(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(all); !slices.Contains(got, "code") || !slices.Contains(got, "sql") || !slices.Contains(got, "test") || slices.Contains(got, "vulnerabilities") {
		t.Errorf("with no name it runs %v", got)
	}
	for _, test := range []struct {
		args              string
		want              string // the checks, or the error
		pattern, packages string
	}{
		{args: "code", want: "code"},
		{args: "sql code code", want: "code sql"},
		{args: "build", want: "programs modules sql reference"},
		{args: "test code", want: "code test"},
		{args: "vulnerabilities", want: "vulnerabilities"},
		{args: "test", want: "test"},
		{args: "test -run TestA ./internal/runners", want: "test", pattern: "TestA", packages: "./internal/runners"},
		{args: "test ./a ./b", want: "test", packages: "./a ./b"},
		{args: "test ./a -run TestA", want: "-run goes before the packages"},
		{args: "test -short", want: "flag provided but not defined: -short"},
		{args: "-run TestA", want: `there is no check "-run"`},
		{args: "tests", want: `there is no check "tests"`},
		{args: "-", want: `there is no check "-"`},
	} {
		t.Run(test.args, func(t *testing.T) {
			a, err := read(strings.Fields(test.args))
			got := strings.Join(names(a), " ")
			if err != nil {
				got = err.Error()
			}
			if got != test.want || a.pattern != test.pattern || strings.Join(a.packages, " ") != test.packages {
				t.Errorf("got %q, the pattern %q and the packages %q", got, a.pattern, a.packages)
			}
		})
	}
	for _, args := range [][]string{{"-h"}, {"--help"}, {"test", "-h"}} {
		if a, err := read(args); err != nil || !a.help {
			t.Errorf("%v asks for no help: %v", args, err)
		}
	}
}

// A module that is not brought before the checks begin is not there for them.
func TestACallBringsTheModulesOfItsTools(t *testing.T) {
	for args, want := range map[string]string{"programs": ".", "sql": ". tools/sqlc", "code": ". tools/golangci", "lint": ". tools/actionlint tools/golangci",
		"vulnerabilities": ". tools/govulncheck", "modules": ". tools/actionlint tools/golangci tools/govulncheck tools/sqlc"} {
		a, err := read([]string{args})
		if got := strings.Join(a.modules(), " "); err != nil || got != want {
			t.Errorf("%s brings %q, %v; want %q", args, got, err, want)
		}
	}
}

func TestARunThatJudgesNothingSaysSo(t *testing.T) {
	for args, want := range map[string]code{"-h": partial, "nothing": stopped} {
		var out strings.Builder
		if got := run(t.Context(), []string{args}, &out); got != want || !strings.Contains(out.String(), "golangci-lint") {
			t.Errorf("%s ends with %d and says %q", args, got, out.String())
		}
	}
}

// A module that is wrong is told before any check begins, and by its own name.
func TestAWrongModuleEndsTheCall(t *testing.T) {
	planted := plant(t, map[string]string{"go.mod": "module example.test/a\n\ngo 1.25\n", "tools/sqlc/go.mod": "nonsense\n",
		"a.go": "package a\n\nfunc A() int { return 1 }\n", "a_test.go": "package a\n\nimport \"testing\"\n\nfunc TestA(*testing.T) { A() }\n"})
	if out, err := exec.Command("git", "init", "-q", planted.root).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Chdir(planted.root)
	for call, want := range map[string]code{"test ./...": holds, "sql": broken} {
		var out strings.Builder
		if got := run(t.Context(), strings.Fields(call), &out); got != want || strings.Contains(out.String(), "download") != (want == broken) {
			t.Errorf("%s ends with %d and says\n%s", call, got, out.String())
		}
	}
}

func TestAReportTellsEachProblemOnce(t *testing.T) {
	var out strings.Builder
	r := newReport(&out, false, callLimit)
	r.add("modules", verdict{read: 1, unit: "modules", problems: []problem{{path: "a.go", line: 3, what: "not of a compiler"}}}, 0)
	r.add("code", verdict{read: 2, unit: "files", problems: []problem{
		{path: "a.go", line: 3, what: "wrong", compile: true}, {path: "b.go", what: "dead", detail: []string{"::error::no order"}}}}, 0)
	r.add("programs", verdict{read: 1, unit: "platforms", problems: []problem{{path: "a.go", line: 3, what: "wrong too", compile: true}}}, 0)
	r.add("reference", verdict{read: 2, unit: "files", problems: []problem{{path: "a.go", line: 3, what: "no compiler told it"}}}, 0)
	r.add("sql", verdict{read: 0, unit: "files"}, 0)
	r.add("test", verdict{read: 5, unit: "tests", waits: []string{"2 tests"}, err: errors.New("no\nanswer")}, 0)
	if got := r.close(); got != broken {
		t.Errorf("ended with %d", got)
	}
	want := `FAIL  modules         1 modules, 0.0 s
      a.go:3: not of a compiler
FAIL  code            2 files, 0.0 s
      a.go:3: wrong
      b.go: dead
      | ::error::no order
FAIL  programs        1 platforms, 0.0 s
      a.go:3: what code told
FAIL  reference       2 files, 0.0 s
      a.go:3: no compiler told it
PART  sql             0 files, 0.0 s
      it found nothing to judge
STOP  test            5 tests, 0.0 s
      it could not judge: no
      | answer
      left to another call: 2 tests
check: 1, it does not hold: code, modules, programs, reference; it could not judge: test; it judged nothing or a part: sql
`
	if out.String() != want {
		t.Errorf("got\n%s", out.String())
	}
}

// A computer that lacks a program leaves its check to GitHub and may pass, but
// not when that check is all that the call asked for.
func TestACallThatLeavesEverythingJudgesNothing(t *testing.T) {
	waits := verdict{unit: "files", waits: []string{"each script"}}
	for _, test := range []struct {
		others []verdict
		want   code
		last   string
	}{
		{nil, partial, "check: 3, all that it asked for is left to another call"},
		{[]verdict{{read: 1, unit: "files"}}, holds, "check: 0, the tree holds, but for what is left to another call"},
	} {
		var out strings.Builder
		r := newReport(&out, false, callLimit)
		r.add("scripts", waits, 0)
		for _, v := range test.others {
			r.add("code", v, 0)
		}
		if got := r.close(); got != test.want || !strings.HasSuffix(out.String(), test.last+"\n") {
			t.Errorf("ended with %d and said\n%s", got, out.String())
		}
		if !strings.HasPrefix(out.String(), "LEFT  scripts") {
			t.Errorf("said\n%s", out.String())
		}
	}
}

func TestGitHubShowsEachProblemOnItsLine(t *testing.T) {
	var out strings.Builder
	r := newReport(&out, true, callLimit)
	many := []problem{{path: "a,b.go", line: 3, what: "50% of\nit: wrong"}, {path: "c.go", what: "dead"}}
	for i := range annotations {
		many = append(many, problem{path: "d.go", line: i + 1, what: "x"})
	}
	r.add("code", verdict{read: 1, problems: many}, 0)
	r.close()
	var notes []string
	for line := range strings.Lines(out.String()) {
		if strings.HasPrefix(line, "::") {
			notes = append(notes, strings.TrimSpace(line))
		}
	}
	if len(notes) != annotations {
		t.Fatalf("%d orders: %v", len(notes), notes)
	}
	same(t, []string{notes[0], notes[1], notes[annotations-1]},
		"::error file=a%2Cb.go,line=3,title=code::50%25 of%0Ait: wrong",
		"::error file=c.go,line=1,title=code::dead",
		"::error title=check::3 problems more, in the log of this step")
}

func TestPlacesAreThoseOfTheTree(t *testing.T) {
	planted := plant(t, map[string]string{"a/b.go": "", "c.sql": ""})
	said := strings.Join([]string{
		"# example.test/a",
		"a/b.go:3:9: undefined: x",
		"\tmore of it",
		planted.path("c.sql") + ":7: no such table",
		"/elsewhere/a/b.go:5:1: another tree",
		"_testmain.go:60: a file that go wrote",
	}, "\n")
	found := planted.places(said)
	same(t, shown(found), "a/b.go:3: undefined: x", "c.sql:7: no such table")
	if want := []string{"\tmore of it"}; !slices.Equal(found[0].detail, want) {
		t.Errorf("the detail is %q", found[0].detail)
	}
}

// How many times and when is tested beside the package again.
func TestADownloadThatHangsIsTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start, tried := time.Now(), 0
		err := repeated(t.Context(), func(ctx context.Context) error {
			if tried++; tried > 1 {
				return nil
			}
			<-ctx.Done()
			if err, took := context.Cause(ctx), time.Since(start); err.Error() != "the limit of 1m30s ended" || took != 90*time.Second {
				t.Errorf("the first try ended after %s with %v", took, err)
			}
			return ctx.Err()
		})
		if err != nil || tried != 2 {
			t.Errorf("%d tries gave %v", tried, err)
		}
	})
}

// TestACallEndsByItsLimit, which is the one of the check that needs the most. What
// hung is named by the call: the machine of a job that is cut says nothing of it.
func TestACallEndsByItsLimit(t *testing.T) {
	planted := plant(t, map[string]string{"go.mod": "module example.test/a\n\ngo 1.25\n"})
	if out, err := exec.Command("git", "init", "-q", planted.root).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Chdir(planted.root)
	all := checks
	t.Cleanup(func() { checks = all })
	hangs := func(ctx context.Context, _ *tree, _ asked) verdict {
		<-ctx.Done()
		return verdict{err: context.Cause(ctx)}
	}
	checks = []check{{name: "slow", limit: 2 * callLimit, judge: hangs}, {name: "hangs", limit: callLimit, judge: hangs}}
	for call, want := range map[string]time.Duration{"hangs": callLimit, "slow": 2 * callLimit, "hangs slow": 2 * callLimit} {
		synctest.Test(t, func(t *testing.T) {
			var out strings.Builder
			start := time.Now()
			got := run(t.Context(), strings.Fields(call), &out)
			if took := time.Since(start); got != stopped || took != want || !strings.Contains(out.String(), "the limit of "+want.String()+" ended") ||
				!strings.HasSuffix(out.String(), " more than half of the "+want.String()+" that a call has\n") {
				t.Errorf("%s ended with %d after %s and said %s", call, got, took, out.String())
			}
		})
	}
}

// TestASlowCallSaysSo: a call goes on being slower than the one before it, and no
// limit says so until the day when it fails a tree that holds.
func TestASlowCallSaysSo(t *testing.T) {
	const late = "; it took 6m1s, more than half of the 12m0s that a call has"
	for _, test := range []struct {
		name   string
		limit  time.Duration
		took   time.Duration
		github bool
		v      verdict
		last   string
		warned bool
	}{
		{"half of it", callLimit, callLimit / 2, true, verdict{read: 1}, "check: 0, the tree holds", false},
		{"more than half of it", callLimit, callLimit/2 + time.Second, true, verdict{read: 1}, "check: 0, the tree holds" + late, true},
		{"half of a longer one", 2 * callLimit, callLimit, true, verdict{read: 1}, "check: 0, the tree holds", false},
		{"on a computer", callLimit, callLimit/2 + time.Second, false, verdict{read: 1}, "check: 0, the tree holds" + late, false},
		{"a tree that does not hold", callLimit, callLimit/2 + time.Second, true, verdict{read: 1, problems: []problem{{path: "a.go", what: "wrong"}}},
			"check: 1, it does not hold: tests" + late, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var out strings.Builder
				r := newReport(&out, test.github, test.limit)
				<-time.After(test.took)
				r.add("tests", test.v, test.took)
				r.close()
				if !strings.HasSuffix(out.String(), test.last+"\n") || strings.Contains(out.String(), "::warning title=check::it took") != test.warned {
					t.Errorf("it said %s", out.String())
				}
			})
		})
	}
}

// What hung is named only while each limit is under the next: the one of a package
// and the one of its call.
func TestEachLimitIsUnderTheNext(t *testing.T) {
	for call, of := range map[string]where{tests: anywhere, docker + " -cell " + named: besideDocker} {
		if ask, err := read(strings.Fields(call)); err != nil || of.whole >= ask.limit() {
			t.Errorf("%s: a package has %s and the call %s, %v", call, of.whole, ask.limit(), err)
		}
	}
}

// A check that has the function of another judges nothing, and its line in the
// report still says that it holds.
func TestEachCheckHasAFunctionOfItsOwn(t *testing.T) {
	of := map[uintptr]string{}
	for _, c := range checks {
		at := reflect.ValueOf(c.judge).Pointer()
		if other, taken := of[at]; taken {
			t.Errorf("%s and %s are judged by one function", other, c.name)
		}
		of[at] = c.name
	}
}

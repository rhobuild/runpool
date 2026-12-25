// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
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
	r := newReport(&strings.Builder{}, false)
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
	if got := names(all); !slices.Contains(got, "vet") || !slices.Contains(got, "test") || slices.Contains(got, "vulnerabilities") {
		t.Errorf("with no name it runs %v", got)
	}
	for _, test := range []struct {
		args              string
		want              string // the checks, or the error
		pattern, packages string
	}{
		{args: "vet", want: "vet"},
		{args: "sql vet vet", want: "vet sql"},
		{args: "test vet", want: "vet test"},
		{args: "vulnerabilities", want: "vulnerabilities"},
		{args: "test", want: "test"},
		{args: "test -run TestA ./internal/gateway", want: "test", pattern: "TestA", packages: "./internal/gateway"},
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

func TestARunThatJudgesNothingSaysSo(t *testing.T) {
	for args, want := range map[string]code{"-h": partial, "nothing": stopped} {
		var out strings.Builder
		if got := run(t.Context(), []string{args}, &out); got != want || !strings.Contains(out.String(), "staticcheck") {
			t.Errorf("%s ends with %d and says %q", args, got, out.String())
		}
	}
}

// What hung is named only while each limit is under the next: the one of a
// package, the one of the call and the one of the job.
func TestEachLimitIsUnderTheNext(t *testing.T) {
	if of, err := time.ParseDuration(testLimit); err != nil || of >= limit {
		t.Errorf("a package has %s and the call %s: %v", testLimit, limit, err)
	}
	ci, err := os.ReadFile("../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	jobs := 0
	for _, job := range strings.Split(string(ci), "timeout-minutes: ")[1:] {
		if !strings.Contains(job, "run: go tool check") {
			continue
		}
		jobs++
		minutes, _, _ := strings.Cut(job, "\n")
		if of, err := time.ParseDuration(minutes + "m"); err != nil || limit >= of {
			t.Errorf("the call has %s and its job %s minutes: %v", limit, minutes, err)
		}
	}
	if jobs == 0 {
		t.Error("no job gives this command, so this proves nothing")
	}
}

// A module that is wrong is told before any check begins, and by its own name.
func TestAWrongModuleEndsTheCall(t *testing.T) {
	planted := plant(t, map[string]string{"go.mod": "module example.test/a\n\ngo 1.25\n", "a.go": "package a\n", "tools/go.mod": "nonsense\n"})
	if out, err := exec.Command("git", "init", "-q", planted.root).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Chdir(planted.root)
	for name, want := range map[string]code{"format": holds, "staticcheck": broken} {
		var out strings.Builder
		if got := run(t.Context(), []string{name}, &out); got != want || strings.Contains(out.String(), "download") != (want == broken) {
			t.Errorf("%s ends with %d and says\n%s", name, got, out.String())
		}
	}
}

func TestAReportTellsEachProblemOnce(t *testing.T) {
	var out strings.Builder
	r := newReport(&out, false)
	r.add("modules", verdict{read: 1, unit: "modules", problems: []problem{{path: "a.go", line: 3, what: "not of a compiler"}}}, 0)
	r.add("vet", verdict{read: 2, unit: "files", problems: []problem{
		{path: "a.go", line: 3, what: "wrong", compile: true}, {path: "b.go", what: "dead", detail: []string{"::error::no order"}}}}, 0)
	r.add("build", verdict{read: 1, unit: "platforms", problems: []problem{{path: "a.go", line: 3, what: "wrong too", compile: true}}}, 0)
	r.add("format", verdict{read: 2, unit: "files", problems: []problem{{path: "a.go", line: 3, what: "not formatted"}}}, 0)
	r.add("sql", verdict{read: 0, unit: "files"}, 0)
	r.add("test", verdict{read: 5, unit: "tests", waits: []string{"2 tests"}, err: errors.New("no\nanswer")}, 0)
	if got := r.close(); got != broken {
		t.Errorf("ended with %d", got)
	}
	want := `FAIL  modules         1 modules, 0.0 s
      a.go:3: not of a compiler
FAIL  vet             2 files, 0.0 s
      a.go:3: wrong
      b.go: dead
      | ::error::no order
FAIL  build           1 platforms, 0.0 s
      a.go:3: what vet told
FAIL  format          2 files, 0.0 s
      a.go:3: not formatted
PART  sql             0 files, 0.0 s
      it found nothing to judge
STOP  test            5 tests, 0.0 s
      it could not judge: no
      | answer
      left to another call: 2 tests
check: 1, it does not hold: build, format, modules, vet; it could not judge: test; it judged nothing or a part: sql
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
		r := newReport(&out, false)
		r.add("scripts", waits, 0)
		for _, v := range test.others {
			r.add("vet", v, 0)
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
	r := newReport(&out, true)
	many := []problem{{path: "a,b.go", line: 3, what: "50% of\nit: wrong"}, {path: "c.go", what: "dead"}}
	for i := range annotations {
		many = append(many, problem{path: "d.go", line: i + 1, what: "x"})
	}
	r.add("vet", verdict{read: 1, problems: many}, 0)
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
		"::error file=a%2Cb.go,line=3,title=vet::50%25 of%0Ait: wrong",
		"::error file=c.go,line=1,title=vet::dead",
		"::error title=check::3 problems more, in the log of this step")
}

func TestPlacesAreThoseOfTheTree(t *testing.T) {
	planted := plant(t, map[string]string{"a/b.go": "", "c.sql": ""})
	said := strings.Join([]string{
		"# example.test/a",
		"a/b.go:3:9: undefined: x",
		"\tmore of it",
		"vet: a/b.go:3:9: x is undefined, in other words",
		planted.path("c.sql") + ":7: no such table",
		"vet: a/b.go:4:1: syntax",
		"/elsewhere/a/b.go:5:1: another tree",
		"_testmain.go:60: a file that go wrote",
	}, "\n")
	found := planted.places(said)
	same(t, shown(found), "a/b.go:3: undefined: x", "c.sql:7: no such table", "a/b.go:4: syntax")
	if !found[0].compile || found[1].compile || !found[2].compile {
		t.Errorf("what a compiler told is not known: %+v", found)
	}
	if want := []string{"\tmore of it"}; !slices.Equal(found[0].detail, want) {
		t.Errorf("the detail is %q", found[0].detail)
	}
}

func TestADownloadIsTriedThreeTimes(t *testing.T) {
	lost := errors.New("the network is down")
	for _, test := range []struct {
		name  string
		fails int
		want  string
	}{{"the second try passes", 1, ""}, {"no try passes", 5, "after 3 tries: the network is down"}} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tried := 0
				err := again(t.Context(), func(context.Context) error {
					if tried++; tried <= test.fails {
						return lost
					}
					return nil
				})
				got := ""
				if err != nil {
					got = err.Error()
				}
				if got != test.want || tried != min(test.fails+1, tries) {
					t.Errorf("%d tries gave %q", tried, got)
				}
			})
		})
	}
	t.Run("a try that hangs ends", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			err := again(t.Context(), func(ctx context.Context) error {
				<-ctx.Done()
				return context.Cause(ctx)
			})
			if err == nil || !strings.Contains(err.Error(), "the limit of 1m30s ended") {
				t.Errorf("got %v", err)
			}
		})
	})
	t.Run("the call ends and nothing is tried again", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		tried := 0
		if err := again(ctx, func(context.Context) error { tried++; cancel(); return lost }); err == nil || tried != 1 {
			t.Errorf("%d tries gave %v", tried, err)
		}
	})
}

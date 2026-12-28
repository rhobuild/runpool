// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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

// judged gives the verdict of the check that a call runs by this name.
func judged(t *testing.T, planted *tree, name string) verdict {
	t.Helper()
	at := slices.IndexFunc(checks, func(c check) bool { return c.name == name })
	if at < 0 {
		t.Fatalf("there is no check %s", name)
	}
	return checks[at].judge(t.Context(), planted, asked{})
}

func same(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got\n\t%s\nwant\n\t%s", strings.Join(got, "\n\t"), strings.Join(want, "\n\t"))
	}
}

// checkout makes a planted tree a repository of git, and goes to it.
func checkout(t *testing.T, planted *tree) {
	t.Helper()
	if out, err := exec.Command("git", "init", "-q", planted.root).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Chdir(planted.root)
}

func TestACodeSaysWhatWasJudged(t *testing.T) {
	failed := errors.New("no answer")
	for name, test := range map[string]struct {
		v    verdict
		want code
	}{
		"it read some and found nothing":      {verdict{read: 1}, holds},
		"it read nothing":                     {verdict{}, partial},
		"it left a part":                      {verdict{read: 1, left: []string{"a"}}, partial},
		"another call judges all of it":       {verdict{waits: []string{"a"}}, holds},
		"it could not judge":                  {verdict{read: 1, left: []string{"a"}, err: failed}, stopped},
		"it found something before it failed": {verdict{problems: []problem{{}}, err: failed}, broken},
	} {
		if got := test.v.code(); got != test.want {
			t.Errorf("%s: got %d, want %d", name, got, test.want)
		}
	}
}

func TestACallNamesItsChecks(t *testing.T) {
	for args, want := range map[string]string{ // the checks and what they are asked for, or the error
		"":                             "code workflows scripts message programs modules sql reference test",
		"sql code code":                "code sql",
		"test -run TestA ./a ./b":      "test TestA ./a ./b",
		"test ./a -run TestA":          "-run goes before the packages",
		"tests":                        `there is no check "tests"`,
		"docker -cell " + named:        "docker",
		"docker -cell mine":            `no machine has the name "mine"`,
		"docker -cell " + named + " x": `docker takes nothing but its flags, and this is "x"`,
		"docker -cell " + named + " -version v2.0.0": `"" is no image by its digest`, // a release is asked for whole
		"docker":        "docker needs -cell NAME, the machine that it runs on",
		"images docker": "docker is asked for alone",
	} {
		a, err := read(strings.Fields(args))
		var got []string
		for _, c := range a.checks {
			got = append(got, c.name)
		}
		if a.pattern != "" {
			got = append(got, a.pattern)
		}
		if said := strings.Join(append(got, a.packages...), " "); err == nil && said != want || err != nil && !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%q asks for %q, %v; want %q", args, said, err, want)
		}
	}
}

// Each call goes the whole way, from its words to its code. A module that is wrong is told
// before any check begins, and what a suite says that waits for GitHub is told as it comes.
func TestACallEndsWithWhatItFound(t *testing.T) {
	checkout(t, plant(t, map[string]string{"go.mod": goMod, "tools/sqlc/go.mod": "nonsense\n",
		answers + "/a_test.go": "package a\n\nimport \"testing\"\n\nfunc TestSays(t *testing.T) { t.Log(\"it waits\") }\n"}))
	for call, want := range map[string]struct {
		code code
		says string
	}{
		"-h":         {partial, "golangci-lint"},
		"nothing":    {stopped, `there is no check "nothing"`},
		"test ./...": {holds, "check: 0, the tree holds"},
		"answers":    {holds, "it waits\n"},
		"sql":        {broken, "tools/sqlc/go.mod:1: unknown directive: nonsense"},
	} {
		var out strings.Builder
		if got := run(t.Context(), strings.Fields(call), &out); got != want.code || !strings.Contains(out.String(), want.says) {
			t.Errorf("%s ends with %d and says\n%s", call, got, out.String())
		}
	}
}

func TestAReportTellsEachProblemOnce(t *testing.T) {
	var out strings.Builder
	r := newReport(&out, true, callLimit)
	r.add("code", verdict{read: 2, unit: "files", problems: []problem{
		{path: "a.go", line: 3, what: "wrong", compile: true}, {path: "b.go", what: "50% of it", detail: []string{"::error::no order"}}}}, 0)
	r.add("programs", verdict{read: 1, unit: "platforms", problems: []problem{{path: "a.go", line: 3, what: "wrong too", compile: true}}}, 0)
	r.add("sql", verdict{unit: "files"}, 0)
	r.add("test", verdict{read: 5, unit: "tests", waits: []string{"2 tests"}, left: []string{"one"}, err: errors.New("no\nanswer")}, 0)
	if got := r.close(); got != broken {
		t.Errorf("ended with %d", got)
	}
	want := `FAIL  code            2 files, 0.0 s
      a.go:3: wrong
      b.go: 50% of it
      | ::error::no order
FAIL  programs        1 platforms, 0.0 s
      a.go:3: what code told
PART  sql             0 files, 0.0 s
      it found nothing to judge
STOP  test            5 tests, 0.0 s
      it could not judge: no
      | answer
      not judged: one
      left to another call: 2 tests
::error file=a.go,line=3,title=code::wrong
::error file=b.go,line=1,title=code::50%25 of it
check: 1, it does not hold: code, programs; it could not judge: test; it judged nothing or a part: sql
`
	if out.String() != want {
		t.Errorf("got\n%s", out.String())
	}
}

// A computer that lacks a program leaves its check to GitHub and may pass, but
// not when that check is all that the call asked for.
func TestACallThatLeavesEverythingJudgesNothing(t *testing.T) {
	var out strings.Builder
	r := newReport(&out, false, callLimit)
	r.add("scripts", verdict{waits: []string{"each script"}}, 0)
	if got := r.close(); got != partial || !strings.HasPrefix(out.String(), "LEFT ") {
		t.Errorf("alone it ended with %d and said\n%s", got, out.String())
	}
	r.add("code", verdict{read: 1}, 0)
	if got := r.close(); got != holds {
		t.Errorf("beside another it ended with %d", got)
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func found(rule, file string, line int, text string) issue {
	one := issue{FromLinter: rule, Text: text}
	one.Pos.Filename, one.Pos.Line = file, line
	return one
}

func idle(exceptions ...string) (one linted) {
	for _, exception := range exceptions {
		one.Report.Warnings = append(one.Report.Warnings, struct{ Tag, Text string }{Text: "Skipped 0 issues by rules: [" + exception + "]"})
	}
	return one
}

func TestWhatTheRulesRefuse(t *testing.T) {
	planted := plant(t, map[string]string{"a/a.go": "", "a/a_test.go": "", rules: "linters:\n" +
		"  - {path: '^a/[^/]+$', linters: [noctx]}\n  - {path: '^a/[^/]+$', linters: [errcheck]}\n"})
	const first, second = `Path: "^a/[^/]+$", Linters: "noctx"`, `Path: "^a/[^/]+$", Linters: "errcheck"`

	linux, windows := idle(first, second), idle(second)
	linux.Issues = []issue{found("unused", "a/a.go", 3, "func f is unused")}
	windows.Report.Warnings = append(windows.Report.Warnings, struct{ Tag, Text string }{Text: "a rule was left out"})
	problems, left := planted.refusals([]linted{linux, windows})
	same(t, shown(problems), "a/a.go:3: func f is unused (unused)",
		".golangci.yml:3: it excuses nothing now, so delete it: ["+second+"]")
	same(t, left, "a rule was left out")

	linux.Issues = []issue{
		found("typecheck", "a/a.go", 1, ": # example.test/a [example.test/a.test]\na/a_test.go:5:2: undefined: x\na/a_test.go:9:2: undefined: y"),
		found("typecheck", "a/a.go", 4, ": found packages a and b\nin a"),
	}
	problems, _ = planted.refusals([]linted{linux})
	same(t, shown(problems), "a/a_test.go:5: undefined: x", "a/a_test.go:9: undefined: y",
		"a/a.go:4: found packages a and b")
	for _, p := range problems {
		if !p.compile {
			t.Errorf("the checks that compile will tell it again: %+v", p)
		}
	}
}

// Each build has files that the others do not, and some stand behind a tag.
func TestTheLinterIsToldWhichBuildItReads(t *testing.T) {
	const module = "module example.test/a\n\ngo 1.25\n"
	planted := plant(t, map[string]string{"go.mod": module, "a.go": "package a\n", "a_windows.go": "package a\n",
		"tools/golangci/go.mod": module + "\ntool example.test/a/golangci-lint\n",
		"golangci-lint/main.go": "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() {\n" +
			"\tfmt.Printf(`{\"Report\":{\"Warnings\":[{\"Text\":\"%s %s %s\"}]}}`, os.Getenv(\"GOOS\"), os.Getenv(\"GOPROXY\"), os.Args[3])\n}\n"})
	v := judgeCode(t.Context(), planted, asked{})
	if v.err != nil {
		t.Fatal(v.err)
	}
	same(t, v.left, "linux off --build-tags="+tags, "windows off --build-tags="+tags)
}

func TestARunOfTheLinterThatJudgedNothing(t *testing.T) {
	planted := plant(t, nil)
	for _, test := range []struct{ name, says, ends, want string }{
		{"it found nothing", `{"Issues":[]}`, "0", ""},
		{"it found something", `{"Issues":[{"Text":"wrong"}]}`, "1", ""},
		{"it says no JSON", "no rules here", "0", "ended with 0: no rules here"},
		{"it failed and found nothing", `{"Issues":[]}`, "1", "ended with 1"},
		{"it could not load a package", `{"Issues":[],"Report":{"Error":"no package"}}`, "0", "no package"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := planted.golangci(t.Context(), planted.root, []string{"CHECK_TEST_SAYS=" + test.says, "CHECK_TEST_ENDS=" + test.ends,
				"GORACE=atexit_sleep_ms=0"}, os.Args[0])
			if got := fmt.Sprint(err); (err == nil) != (test.want == "") || !strings.Contains(got, test.want) && err != nil {
				t.Errorf("it said %v; want %q", err, test.want)
			}
		})
	}
}

func TestEachRuleHasItsPlantedFault(t *testing.T) {
	body, err := os.ReadFile("../../" + rules)
	if err != nil {
		t.Fatal(err)
	}
	var settings struct{ Linters, Formatters struct{ Enable []string } }
	if err := yaml.Unmarshal(body, &settings); err != nil {
		t.Fatal(err)
	}
	if len(settings.Linters.Enable) == 0 || len(settings.Formatters.Enable) == 0 {
		t.Error("the settings name no rule, so this proves nothing")
	}
	for _, rule := range append(settings.Linters.Enable, settings.Formatters.Enable...) {
		if !slices.ContainsFunc(planted, func(f fault) bool { return f.rule == rule }) {
			t.Errorf("%s has no fault in planted.go that shows that it is on", rule)
		}
	}
}

func TestARuleThatLetsItsFaultPass(t *testing.T) {
	var all []issue
	for i, f := range planted {
		all = append(all, found(f.rule, fmt.Sprintf("%d/a.go", i), 1, "refused"))
	}
	said := idle("a folder that is not there")
	said.Issues = all
	if passed, err := letPass(said); err != nil || len(passed) > 0 {
		t.Errorf("each fault was refused, and it tells %v, %v", shown(passed), err)
	}
	all[0].FromLinter = "unused" // another rule that tells the place does not count
	passed, err := letPass(linted{Issues: all[:len(all)-1]})
	last := planted[len(planted)-1]
	if err != nil {
		t.Error(err)
	}
	same(t, shown(passed), ".golangci.yml: "+planted[0].rule+" lets this pass: "+planted[0].what,
		".golangci.yml: "+last.rule+" lets this pass: "+last.what, ".golangci.yml: "+silent)

	all[1].FromLinter = "typecheck"
	if _, err := letPass(said); err == nil {
		t.Error("a planted fault that does not compile asks no rule, and it says nothing")
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"os"
	"runtime"
	"strings"
	"testing"
)

// Each check hears the program that it runs. The programs are stand-ins that
// say what SAYS holds, so that this needs none of the tools, and the planted
// files are those that each check asks for.
func TestEachCheckHearsItsProgram(t *testing.T) {
	const (
		standIn = "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() {\n\tfmt.Println(os.Getenv(\"SAYS\"))\n" +
			"\tif os.Getenv(\"ENDS\") != \"0\" {\n\t\tos.Exit(1)\n\t}\n}\n"
		builder = "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() {\n\tif said := os.Getenv(\"SAYS\"); said != \"\" {\n" +
			"\t\tfmt.Fprintln(os.Stderr, said)\n\t\tos.Exit(1)\n\t}\n\tfor i := 2; i < len(os.Args); i += 2 {\n\t\tfmt.Println(\"dist/\" + os.Args[i])\n\t}\n}\n"
		generator = "package main\n\nimport \"os\"\n\nfunc main() {\n\t_ = os.MkdirAll(\"docs/reference/cli\", 0o700)\n" +
			"\t_ = os.WriteFile(\"docs/reference/cli/a.md\", []byte(\"new\\n\"), 0o600)\n}\n"
		module = "module example.test/a\n\ngo 1.25\n"
	)
	// The faults that the check plants stand in folders with a number, so a linter
	// that tells the one of a.go alone lets each of them pass.
	unrefused := []string{"dead/dead.go: no build of this tree reads it", "a.go:1: func f is unused (unused)"}
	for _, f := range planted {
		unrefused = append(unrefused, rules+": "+f.rule+" lets this pass: "+f.what)
	}
	unrefused = append(unrefused, rules+": "+silent)
	files := map[string]string{
		"go.mod": module, "tools/go.mod": module + "\ntool (\n", "a.go": "package a\n", "a.sh": "", "sqlc.yaml": "",
		".github/workflows/a.yml": "", "internal/legacy/store/query/a.sql": "", "docs/reference/cli/a.md": "old\n",
		"build/main.go": builder, "internal/legacy/command/gen/main.go": generator, "bin/shellcheck/main.go": standIn, "dead/dead.go": "//go:build nowhere\n\npackage dead\n",
		"fake/golangci-lint/main.go": standIn, "tools/golangci/go.mod": module + "\ntool example.test/a/fake/golangci-lint\n",
	}
	for _, name := range []string{"actionlint", "govulncheck", "sqlc"} {
		files["fake/"+name+"/main.go"] = standIn
		files["tools/go.mod"] += "\texample.test/a/fake/" + name + "\n"
	}
	files["tools/go.mod"] += ")\n"
	for _, example := range examples {
		files[example] = ""
	}
	planted := plant(t, files)
	here := "dist/" + runtime.GOOS + "/" + runtime.GOARCH + "/runpool"
	for program, source := range map[string]string{"bin/shellcheck/shellcheck": "./bin/shellcheck", here: "./bin/shellcheck"} {
		if _, err := planted.run(t.Context(), offline, "go", "build", "-o", planted.path(program), source); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", planted.path("bin/shellcheck")+string(os.PathListSeparator)+os.Getenv("PATH"))

	for _, test := range []struct {
		name       string
		judge      func(context.Context, *tree, asked) verdict
		says, ends string
		want       []string
	}{
		{"golangci-lint", judgeCode, `{"Issues":[{"FromLinter":"unused","Text":"func f is unused","Pos":{"Filename":"a.go","Line":1}}]}`, "1", unrefused},
		{"actionlint", judgeWorkflows, ".github/workflows/a.yml:3:1: wrong", "1", []string{".github/workflows/a.yml:3: wrong"}},
		{"sqlc", judgeSQL, "internal/legacy/store/query/a.sql:2:1: wrong", "1", []string{"internal/legacy/store/query/a.sql:2: wrong"}},
		{"shellcheck", judgeScripts, "a.sh:2:1: note: wrong", "1", []string{"a.sh:2: note: wrong"}},
		{"govulncheck", judgeVulnerabilities, `{"finding":{"osv":"GO-1","trace":[{"module":"m","version":"v1","function":"F"}]}}`, "0",
			[]string{"go.mod: GO-1: m v1 has a known fault that this tree reaches, and no version corrects it yet"}},
		{"the generator of the reference", judgeReference, "", "", []string{
			"docs/reference/cli/a.md:1: it is not what its generator writes: run go generate ./internal/legacy/command/..."}},
		{"the build", judgePrograms, "a.go:1:1: undefined: x", "1", []string{"a.go:1: undefined: x"}},
		{"the program that reads the examples", judgePrograms, "", "1", []string{
			examples[0] + ": the program refuses this example", examples[1] + ": the program refuses this example"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("SAYS", test.says)
			t.Setenv("ENDS", test.ends)
			v := test.judge(t.Context(), planted, asked{})
			if v.err != nil {
				t.Fatal(v.err)
			}
			same(t, shown(v.problems), test.want...)
			if len(v.left) > 0 {
				t.Errorf("it leaves %s", strings.Join(v.left, ", "))
			}
		})
	}
}

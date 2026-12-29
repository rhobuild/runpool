// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
)

// Each check hears the program that it runs. The programs are stand-ins that
// say what SAYS holds, with their own folder for HERE, so that this needs none of the
// tools, and the planted files are those that each check asks for. A check is taken by its name, since one that has
// the function of another judges nothing and says that it holds.
func TestEachCheckHearsItsProgram(t *testing.T) {
	const (
		standIn = "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"path/filepath\"\n\t\"strings\"\n)\n\nfunc main() {\n" +
			"\there, _ := os.Getwd()\n\tfmt.Println(strings.ReplaceAll(os.Getenv(\"SAYS\"), \"HERE\", filepath.ToSlash(here)))\n" +
			"\tif os.Getenv(\"ENDS\") != \"0\" {\n\t\tos.Exit(1)\n\t}\n}\n"
		builder = "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() {\n\tif said := os.Getenv(\"SAYS\"); said != \"\" {\n" +
			"\t\tfmt.Fprintln(os.Stderr, said)\n\t\tos.Exit(1)\n\t}\n\tfor i := 2; i < len(os.Args); i += 2 {\n\t\tfmt.Println(\"dist/\" + os.Args[i])\n\t}\n}\n"
		generator = "package main\n\nimport \"os\"\n\nfunc main() {\n\t_ = os.MkdirAll(\"docs/reference/cli\", 0o700)\n" +
			"\t_ = os.WriteFile(\"docs/reference/cli/a.md\", []byte(\"new\\n\"), 0o600)\n}\n"
		page = "package main\n\nimport \"os\"\n\nfunc main() {\n\t_ = os.Mkdir(\"docs\", 0o700)\n" +
			"\t_ = os.WriteFile(\"docs/cli.md\", []byte(\"new\\n\"), 0o600)\n}\n"
		// GO-1 is told once, GO-2 is in a package that nothing calls, and GO-3 is reached from elsewhere.
		vulnerable = `{"config":{"scan_level":"symbol"}}
{"finding":{"osv":"GO-1","fixed_version":"v1.2.0","trace":[{"module":"m.test/a","version":"v1.1.0"}]}}
{"finding":{"osv":"GO-1","fixed_version":"v1.2.0","trace":[{"module":"m.test/a","version":"v1.1.0","function":"Read"},{"function":"main","position":{"filename":"HERE/a.go","line":9}}]}}
{"finding":{"osv":"GO-1","trace":[{"module":"m.test/a","version":"v1.1.0","function":"Other"}]}}
{"finding":{"osv":"GO-2","trace":[{"module":"m.test/b","version":"v0.1.0","package":"m.test/b"}]}}
{"finding":{"osv":"GO-3","trace":[{"module":"stdlib","version":"v1.27.5","function":"Serve","position":{"filename":"/elsewhere/server.go","line":7}}]}}`
	)
	// The faults that the check plants stand in folders with a number, so a linter
	// that tells the one of a.go alone lets each of them pass.
	unrefused := []string{"dead/dead.go: no build of this tree reads it", "a.go:1: func f is unused (unused)", "b/a.go:1: func f is unused (unused)"}
	for _, f := range planted {
		unrefused = append(unrefused, rules+": "+f.rule+" lets this pass: "+f.what)
	}
	unrefused = append(unrefused, rules+": "+silent)
	files := map[string]string{
		"go.mod": goMod, "a.go": "package a\n", "b/go.mod": "module example.test/b\n\ngo 1.25\n", "b/a.go": "package b\n", "sqlc.yaml": "",
		".github/workflows/a.yml": "", "internal/legacy/store/query/a.sql": "", "docs/reference/cli/a.md": "old\n", "docs/cli.md": "old\n",
		"tools/build/main.go": builder, "tools/reference/main.go": page, "internal/legacy/command/gen/main.go": generator, "bin/shellcheck/main.go": standIn, "dead/dead.go": "//go:build nowhere\n\npackage dead\n",
		"fake/golangci-lint/main.go": standIn, "tools/golangci/go.mod": goMod + "\ntool example.test/a/fake/golangci-lint\n",
		example: "",
	}
	for _, name := range []string{"actionlint", "govulncheck", "sqlc"} {
		files["fake/"+name+"/main.go"] = standIn
		files["tools/"+name+"/go.mod"] = goMod + "\ntool example.test/a/fake/" + name + "\n"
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
		check      string
		says, ends string
		want       []string
	}{
		{"golangci-lint", "code", `{"Issues":[{"FromLinter":"unused","Text":"func f is unused","Pos":{"Filename":"a.go","Line":1}}]}`, "1", unrefused},
		{"actionlint", "workflows", ".github/workflows/a.yml:3:1: wrong", "1", []string{".github/workflows/a.yml:3: wrong"}},
		{"sqlc", "sql", "internal/legacy/store/query/a.sql:2:1: wrong", "1", []string{"internal/legacy/store/query/a.sql:2: wrong"}},
		{"govulncheck", "vulnerabilities", vulnerable, "0", []string{
			"a.go:9: GO-1: m.test/a v1.1.0 has a known fault that this tree reaches, and v1.2.0 corrects it",
			"go.mod: GO-3: stdlib v1.27.5 has a known fault that this tree reaches, and no version corrects it yet",
			"b/a.go:9: GO-1: m.test/a v1.1.0 has a known fault that this tree reaches, and v1.2.0 corrects it",
			"b/go.mod: GO-3: stdlib v1.27.5 has a known fault that this tree reaches, and no version corrects it yet"}},
		{"the generators of the reference", "reference", "", "", []string{
			"docs/cli.md:1: it is not what its generator writes: run go run ./tools/reference",
			"docs/reference/cli/a.md:1: it is not what its generator writes: run go generate ./internal/legacy/command/..."}},
		{"the build", "programs", "a.go:1:1: undefined: x", "1", []string{"a.go:1: undefined: x"}},
		{"the program that reads the example", "programs", "", "1", []string{example + ": the program refuses this example"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("SAYS", test.says)
			t.Setenv("ENDS", test.ends)
			v := judged(t, planted, test.check)
			if v.err != nil {
				t.Fatal(v.err)
			}
			same(t, shown(v.problems), test.want...)
			if len(v.left) > 0 {
				t.Errorf("it leaves %s", strings.Join(v.left, ", "))
			}
		})
	}
	// A scan that could not ask the database of Go finds nothing either, and each try of it fails.
	t.Setenv("SAYS", `{"config":{"scan_level":"symbol"}}`)
	t.Setenv("ENDS", "1")
	synctest.Test(t, func(t *testing.T) {
		if v := judged(t, planted, "vulnerabilities"); v.code() != stopped {
			t.Errorf("a scan that failed ended with %d", v.code())
		}
	})
}

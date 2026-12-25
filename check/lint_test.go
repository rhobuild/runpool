// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestMain lets this program stand for the command, and for the tools that a
// check starts: with the variable set it says and ends as the variable tells it.
func TestMain(m *testing.M) {
	if call, ok := os.LookupEnv("CHECK_TEST_CALL"); ok {
		os.Args = append(os.Args[:1], strings.Fields(call)...)
		main()
	}
	if said, ok := os.LookupEnv("CHECK_TEST_SAYS"); ok {
		fmt.Println(said)
		if os.Getenv("CHECK_TEST_ENDS") == "1" {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestALinterIsReadByWhatItSays(t *testing.T) {
	planted := plant(t, map[string]string{"a.go": ""})
	for _, test := range []struct {
		name, says, ends string
		want             string // the problem, what is left, or the error
		code             code
	}{
		{"it finds something", "a.go:3:1: wrong", "1", "a.go:3: wrong", broken},
		{"it finds something and ends well", "a.go:3:1: wrong", "0", "a.go:3: wrong", broken},
		{"it is silent", "", "0", "", partial}, // the caller says how much was read
		{"it passes and warns", `warning: "./x" matched no packages`, "0", `warning: "./x" matched no packages`, partial},
		{"it fails with no place", "panic: a fault of its own", "1", "ended with 1: panic: a fault of its own", stopped},
	} {
		t.Run(test.name, func(t *testing.T) {
			v := planted.lint(t.Context(), []string{"CHECK_TEST_SAYS=" + test.says, "CHECK_TEST_ENDS=" + test.ends,
				"GORACE=atexit_sleep_ms=0"}, os.Args[0]) // a program with the race detector waits a second to end
			got := strings.Join(slices.Concat(shown(v.problems), v.left), "\n")
			if v.err != nil {
				got = v.err.Error()
			}
			if v.code() != test.code || !strings.HasSuffix(got, test.want) || test.want == "" && got != "" {
				t.Errorf("ended with %d and said %q", v.code(), got)
			}
		})
	}
}

func TestAToolThatIsMissingIsNoFaultOfTheTree(t *testing.T) {
	planted := plant(t, nil)
	if v := planted.lint(t.Context(), nil, planted.path("nowhere")); v.code() != stopped {
		t.Errorf("ended with %d: %+v", v.code(), v)
	}
}

func TestTheFormatOfEachFile(t *testing.T) {
	planted := plant(t, map[string]string{
		"good.go": "package a\n\nfunc f() {}\n", "bad.go": "package a\n\nfunc  f() {}\n", "end.go": "package a\n\n",
		"broken.go": "package a\n\nfunc f( {\n", "other.txt": "func  f",
	})
	v := judgeFormat(t.Context(), planted, asked{})
	if v.read != 4 {
		t.Errorf("read %d files", v.read)
	}
	same(t, shown(v.problems),
		"bad.go:3: it is not in the form of gofmt: run gofmt -w bad.go",
		"broken.go:3: expected ')', found '{'",
		"end.go:2: it is not in the form of gofmt: run gofmt -w end.go")
}

// The builds read each file once: the whole tree for Linux, and of the others
// the packages that have a file of their own.
func TestTheBuildsReadEveryFile(t *testing.T) {
	planted := plant(t, map[string]string{
		"go.mod":              "module example.test/a\n\ngo 1.25\n",
		"a.go":                "package a\n",
		"a_darwin.go":         "package a\n",
		"b/b.go":              "package b\n",
		"b/b_test.go":         "package b_test\n",
		"b/tag.go":            "//go:build " + tags + "\n\npackage b\n",
		"c/c_windows.go":      "package c\n",
		"d/dead.go":           "//go:build nowhere\n\npackage d\n",
		"d/testdata/input.go": "package input\n",
	})
	builds, unread, err := planted.builds(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range builds {
		got = append(got, fmt.Sprint(b.env[0], " ", b.packages, " ", b.files))
	}
	same(t, got, "GOOS=linux [example.test/a example.test/a/b] 4", "GOOS=darwin [example.test/a] 1", "GOOS=windows [example.test/a/c] 1")
	same(t, unread, "d/dead.go", "d/testdata/input.go")
}

func TestWhatIsGeneratedIsComparedBothWays(t *testing.T) {
	planted := plant(t, map[string]string{"source": "", "out/same.md": "a\nb\n", "out/other.md": "a\nb\n", "out/stale.md": "", "out/hand.txt": "", "in/x.md": ""})
	writes := func(files map[string]string) func(string) (output, error) {
		return func(folder string) (output, error) {
			if _, err := os.Stat(folder + "/source"); err != nil {
				return output{}, err
			}
			made := &tree{root: folder}
			if err := os.Mkdir(made.path("out"), 0o700); err != nil {
				return output{}, err
			}
			for name, text := range files {
				if err := os.WriteFile(made.path("out/"+name), []byte(text), 0o600); err != nil {
					return output{}, err
				}
			}
			return output{}, nil
		}
	}
	v := planted.regenerated([]string{"source"}, "out", ".md", "make it",
		writes(map[string]string{"same.md": "a\nb\n", "other.md": "a\nc\n", "new.md": "", "notes": ""}))
	if v.read != 3 || v.err != nil {
		t.Errorf("read %d files: %v", v.read, v.err)
	}
	same(t, shown(v.problems),
		"out/other.md:2: it is not what its generator writes: run make it",
		"out/stale.md: nothing generates it now: delete it",
		"out/new.md: it is generated and is not in the tree: run make it")

	fails := func(says string) func(string) (output, error) {
		return func(string) (output, error) { return output{stderr: says, code: 1}, nil }
	}
	if v := planted.regenerated(nil, "out", ".md", "", fails("in/x.md:4: a wrong source")); v.code() != broken {
		t.Errorf("a wrong source ends with %d", v.code())
	}
	if v := planted.regenerated(nil, "out", ".md", "", fails("no memory")); v.code() != stopped {
		t.Errorf("a generator that fails ends with %d", v.code())
	}
}

// GitHub runs a workflow with either suffix.
func TestTheWorkflowsHaveTwoSuffixes(t *testing.T) {
	planted := plant(t, map[string]string{
		".github/workflows/a.yml": "", ".github/workflows/b.yaml": "", ".github/actionlint.yaml": "",
		"deploy/workflows/c.yml": "", "deploy/compose/compose.yaml": "",
	})
	same(t, planted.workflows(), "test/e2e/controller/testdata/workload.yml",
		".github/workflows/a.yml", ".github/workflows/b.yaml", "deploy/workflows/c.yml")
}

// The check runs the generator itself, so that it writes out of the tree. The
// command that it gives to a person goes by this line.
func TestTheReferenceHasItsDirective(t *testing.T) {
	source, err := os.ReadFile("../internal/command/generate.go")
	if err != nil || !strings.Contains(string(source), "\n//go:generate go run ./gen\n") {
		t.Errorf("go generate ./internal/command/... does not run ./internal/command/gen: %v", err)
	}
}

func TestVetTellsWhatIsWrongAndWhatNoBuildReads(t *testing.T) {
	planted := plant(t, map[string]string{
		"go.mod":    "module example.test/a\n\ngo 1.25\n",
		"a.go":      "package a\n\nimport \"fmt\"\n\nfunc F() { fmt.Printf(\"%d\", \"x\") }\n",
		"b/dead.go": "//go:build nowhere\n\npackage b\n",
	})
	v := judgeVet(t.Context(), planted, asked{})
	same(t, shown(v.problems), `a.go:5: fmt.Printf format %d has arg "x" of wrong type string`, "b/dead.go: no build of this tree reads it")
}

func TestModulesThatAreWrong(t *testing.T) {
	const b = "module example.test/b\n\ngo 1.25\n"
	head := "module example.test/m\n\ngo 1.25\n\nrequire (\n"
	untidy := plant(t, map[string]string{"b/go.mod": b,
		"go.mod": head + "\texample.test/b v1.0.0\n)\n\nreplace example.test/b => ./b\n"})
	same(t, shown(judgeModules(t.Context(), untidy, asked{}).problems), "go.mod:5: it is not tidy: run go mod tidy")

	malformed := plant(t, map[string]string{"go.mod": "module example.test/m\n\ngo 1.25\n", "tools/go.mod": b + "nonsense\n"})
	same(t, shown(malformed.download(t.Context(), []string{".", "tools"}).problems), "tools/go.mod:4: unknown directive: nonsense")

	// The sum of go.mod is read before anything else of the module is asked for.
	proxy := plant(t, map[string]string{"example.test/b/@v/v1.0.0.mod": b, "example.test/b/@v/v1.0.0.info": `{"Version":"v1.0.0"}`})
	t.Setenv("GOPROXY", "file://"+filepath.ToSlash(proxy.root))
	t.Setenv("GOMODCACHE", t.TempDir())
	wrong := plant(t, map[string]string{"go.mod": head + "\texample.test/b v1.0.0\n)\n",
		"go.sum": "example.test/b v1.0.0/go.mod h1:" + strings.Repeat("A", 43) + "=\n"})
	same(t, shown(wrong.download(t.Context(), []string{"."}).problems), "go.sum: a module is not the one of its sum")
}

// go mod download would write v1.2.0 of the module b in this go.mod.
func TestADownloadChangesNothingOfTheTree(t *testing.T) {
	files := map[string]string{
		"go.mod": "module example.test/m\n\ngo 1.25\n\nrequire (\n\texample.test/a v1.0.0\n\texample.test/b v1.0.0\n)\n\n" +
			"replace example.test/a => ./a\n\nreplace example.test/b => ./b\n",
		"a/go.mod": "module example.test/a\n\ngo 1.25\n\nrequire example.test/b v1.2.0\n",
		"b/go.mod": "module example.test/b\n\ngo 1.25\n",
	}
	planted := plant(t, files)
	if v := planted.download(t.Context(), []string{"."}); v.code() != holds {
		t.Fatalf("ended with %d: %+v", v.code(), v)
	}
	if got, err := os.ReadFile(planted.path("go.mod")); err != nil || string(got) != files["go.mod"] {
		t.Errorf("go.mod is now\n%s", got)
	}
}

func TestWhatTidyWouldChange(t *testing.T) {
	diff := `diff current/go.mod tidy/go.mod
--- current/go.mod
+++ tidy/go.mod
@@ -9,7 +9,6 @@
 	example.test/a v1.0.0
-	example.test/b v1.0.0
@@ -20,7 +19,6 @@
-	example.test/c v1.0.0

diff current/go.sum tidy/go.sum
--- current/go.sum
+++ tidy/go.sum
@@ -93,7 +93,6 @@
+example.test/a v1.0.0 h1:x
`
	same(t, shown(untidy(".", diff)), "go.mod:10: it is not tidy: run go mod tidy", "go.sum:93: it is not tidy: run go mod tidy")
	same(t, shown(untidy("tools", diff)), "tools/go.mod:10: it is not tidy: run go -C tools mod tidy",
		"tools/go.sum:93: it is not tidy: run go -C tools mod tidy")
	same(t, shown(untidy(".", "")))
}

func TestAFaultCountsWhenTheTreeCallsIt(t *testing.T) {
	planted := plant(t, map[string]string{"cmd/main.go": ""})
	said := `{"config":{"scan_level":"symbol"}}
{"osv":{"id":"GO-1"}}
{"finding":{"osv":"GO-1","fixed_version":"v1.2.0","trace":[{"module":"m.test/a","version":"v1.1.0"}]}}
{"finding":{"osv":"GO-1","fixed_version":"v1.2.0","trace":[{"module":"m.test/a","version":"v1.1.0","package":"m.test/a/p","function":"Read","receiver":"*T"},
 {"module":"example.test","package":"example.test/cmd","function":"main","position":{"filename":"cmd/main.go","line":9}}]}}
{"finding":{"osv":"GO-1","trace":[{"module":"m.test/a","version":"v1.1.0","function":"Other"}]}}
{"finding":{"osv":"GO-2","trace":[{"module":"m.test/b","version":"v0.1.0","package":"m.test/b"}]}}
{"finding":{"osv":"GO-3","trace":[{"module":"stdlib","version":"v1.27.5","package":"net/http","function":"Serve","position":{"filename":"/elsewhere/server.go","line":7}}]}}
`
	found, err := planted.findings(said)
	if err != nil {
		t.Fatal(err)
	}
	same(t, shown(found),
		"cmd/main.go:9: GO-1: m.test/a v1.1.0 has a known fault that this tree reaches, and v1.2.0 corrects it",
		"go.mod: GO-3: stdlib v1.27.5 has a known fault that this tree reaches, and no version corrects it yet")
	same(t, found[0].detail, "example.test/cmd.main", "m.test/a/p.*T.Read")
	if _, err := planted.findings("no database"); err == nil {
		t.Error("an answer that is none was read")
	}
}

// Each folder whose tests skip is there, so a move does not leave one here that
// excuses nothing, and the tests of its new place are asked for.
func TestTheFoldersThatWaitAreThere(t *testing.T) {
	for _, folder := range slices.Sorted(maps.Keys(waiting)) {
		if list, err := os.ReadDir("../" + folder); err != nil || len(list) == 0 {
			t.Errorf("%s: %v", folder, err)
		}
	}
}

func TestTheExamplesAreThere(t *testing.T) {
	for _, example := range examples {
		if _, err := os.Stat("../" + example); err != nil {
			t.Error(err)
		}
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestMain lets this program stand for the command, and for the tools that a
// check starts: with the variable set it says and ends as the variable tells it.
func TestMain(m *testing.M) {
	if stand, ok := standIns[filepath.Base(os.Args[0])]; ok {
		os.Exit(stand(os.Args[1:]))
	}
	if call, ok := os.LookupEnv("CHECK_TEST_CALL"); ok {
		os.Args = append(os.Args[:1], strings.Fields(call)...)
		main()
		os.Exit(0) // a main that comes back may not run the tests, which start this program again
	}
	if said, ok := os.LookupEnv("CHECK_TEST_SAYS"); ok {
		fmt.Println(said)
		if os.Getenv("CHECK_TEST_ENDS") == "1" {
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-test.") {
		os.Exit(2) // a call that lost its environment may not run the tests, which would make it again
	}
	os.Exit(m.Run())
}

// speaks is the environment in which this program says and ends as a tool would. With the
// race detector a program waits a second to end.
func speaks(says, ends string) []string {
	return []string{"CHECK_TEST_SAYS=" + says, "CHECK_TEST_ENDS=" + ends, "GORACE=atexit_sleep_ms=0"}
}

func TestALinterIsReadByWhatItSays(t *testing.T) {
	planted := plant(t, map[string]string{"a.go": ""})
	for _, test := range []struct {
		name, says, ends string
		want             string // the problem, what is left, or the error
		code             code
	}{
		{"it finds something and ends well", "a.go:3:1: wrong", "0", "a.go:3: wrong", broken},
		{"it passes and warns", `warning: "./x" matched no packages`, "0", `warning: "./x" matched no packages`, partial},
		{"it fails with no place", "panic: a fault of its own", "1", "ended with 1: panic: a fault of its own", stopped},
	} {
		t.Run(test.name, func(t *testing.T) {
			v := planted.lint(t.Context(), speaks(test.says, test.ends), os.Args[0], "a.go")
			got := strings.Join(slices.Concat(shown(v.problems), v.left), "\n")
			if v.err != nil {
				got = v.err.Error()
			}
			if v.code() != test.code || !strings.HasSuffix(got, test.want) {
				t.Errorf("ended with %d and said %q", v.code(), got)
			}
		})
	}
	if v := planted.lint(t.Context(), nil, planted.path("nowhere")); v.code() != stopped {
		t.Errorf("one that is missing ended with %d: %+v", v.code(), v)
	}
}

// The builds read each file once: each module whole for Linux, and of the others
// the packages that have a file of their own.
func TestTheBuildsReadEveryFile(t *testing.T) {
	planted := plant(t, map[string]string{
		"go.mod":         goMod,
		"a.go":           "package a\n",
		"a_darwin.go":    "package a\n",
		"b/b_test.go":    "package b_test\n",
		"b/tag.go":       "//go:build " + tags + "\n\npackage b\n",
		"c/c_windows.go": "package c\n",
		"d/dead.go":      "//go:build nowhere\n\npackage d\n",
		"e/go.mod":       "module example.test/e\n\ngo 1.25\n",
		"e/f/f.go":       "package f\n",
		"g/go.mod":       "module example.test/g\n\ngo 1.25\n",
	})
	builds, unread, err := planted.builds(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range builds {
		got = append(got, fmt.Sprint(b.env[0], " ", b.module, " ", b.folders, " ", b.files))
	}
	same(t, got, "GOOS=linux . [./. ./b] 3", "GOOS=linux e [./f] 1", "GOOS=darwin . [./.] 1", "GOOS=windows . [./c] 1")
	same(t, unread, "d/dead.go")
}

// A module with other bytes than those of its sum is a fault, and one more try does not
// make it another.
func TestAModuleIsTheOneOfItsSum(t *testing.T) {
	const b = "module example.test/b\n\ngo 1.25\n"
	proxy := plant(t, map[string]string{"example.test/b/@v/v1.0.0.mod": b, "example.test/b/@v/v1.0.0.info": `{"Version":"v1.0.0"}`})
	t.Setenv("GOPROXY", "file://"+filepath.ToSlash(proxy.root))
	t.Setenv("GOMODCACHE", t.TempDir())
	planted := plant(t, map[string]string{"go.mod": goMod + "\nrequire example.test/b v1.0.0\n",
		"go.sum": "example.test/b v1.0.0/go.mod h1:" + strings.Repeat("A", 43) + "=\n"})
	same(t, shown(planted.download(t.Context(), []string{"."}).problems), "go.sum: a module is not the one of its sum")
}

func TestAModuleThatIsNotTidyIsTold(t *testing.T) {
	planted := plant(t, map[string]string{"b/go.mod": "module example.test/b\n\ngo 1.25\n",
		"go.mod": goMod + "\nrequire (\n\texample.test/b v1.0.0\n)\n\nreplace example.test/b => ./b\n"})
	same(t, shown(judged(t, planted, "modules").problems), "go.mod:5: it is not tidy: run go mod tidy")
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

// suiteOf writes a module with a test in each way of ending.
func suiteOf(t *testing.T) *tree {
	const head = "package a\n\nimport \"testing\"\n\n"
	return plant(t, map[string]string{
		"go.mod":         "module example.test/a\n\ngo 1.25\n",
		"code/a.go":      "package a\n\nfunc Run() int { return 1 }\n\nfunc Idle() int { return 1 }\n",
		"good/a_test.go": head + "func TestGood(t *testing.T) {}\n",
		"bad/a_test.go": head + "func TestBad(t *testing.T) {\n\tt.Log(\"before\")\n\tt.Run(\"in\", func(t *testing.T) { t.Error(\"it is 2\") })\n}\n\n" +
			"func TestSkips(t *testing.T) { t.Skip(\"no reason\") }\n",
		"panics/a_test.go": head + "func TestPanics(t *testing.T) { panic(\"no way\") }\n\nfunc TestNever(t *testing.T) {}\n",
		"exits/a_test.go":  strings.Replace(head, "import ", "import \"os\"\n\nimport ", 1) + "func TestExits(t *testing.T) { os.Exit(3) }\n",
		"races/a_test.go":  head + "func TestRaces(t *testing.T) {\n\tx, done := 0, make(chan bool)\n\tgo func() { x++; close(done) }(); x++\n\t<-done\n}\n",
		"types/a_test.go":  head + "func TestTypes(t *testing.T) { var _ int = \"x\" }\n",
		"internal/legacy/test/contract/docker/a_test.go": head + "func TestWaits(t *testing.T) { t.Skip(\"no Docker\") }\n",
	})
}

func TestEachWayInWhichATestEnds(t *testing.T) {
	t.Parallel()
	planted := suiteOf(t)
	v := judgeTests(t.Context(), planted, asked{})
	if v.err != nil {
		t.Fatal(v.err)
	}
	got := shown(v.problems)
	slices.Sort(got)
	same(t, got,
		"bad/a_test.go:7: TestBad/in: it is 2",
		"exits/a_test.go:7: TestExits: the program of its package ended while it ran",
		"panics/a_test.go:5: TestPanics: panic: no way [recovered, repanicked]",
		"races/a_test.go:7: TestRaces: a data race",
		"types/a_test.go:5: cannot use \"x\" (untyped string constant) as int value in variable declaration")
	// The order is shuffled, so what follows the panic has run or has not.
	left := slices.DeleteFunc(v.left, func(line string) bool { return strings.HasPrefix(line, "panics: ") })
	same(t, left, "bad/a_test.go:10: TestSkips was skipped: no reason")
	same(t, v.waits, "1 tests of internal/legacy/test/contract/docker, which need a Docker host")
	if v.code() != broken {
		t.Errorf("ended with %d", v.code())
	}
}

func TestACallForSomeTests(t *testing.T) {
	t.Parallel()
	planted := suiteOf(t)
	for _, test := range []struct {
		name, pattern string
		packages      []string
		want          code
		read          int
	}{
		{"one that holds", "TestGood", []string{"example.test/a/good"}, holds, 1},
		{"one that is not there", "TestGone", []string{"example.test/a/good"}, partial, 0},
		{"a subtest that is there", "TestBad/in", []string{"example.test/a/bad"}, broken, 1},
		{"a subtest that is not there", "TestGood/gone", []string{"example.test/a/good"}, partial, 0},
		{"a test beside a subtest that is not there", "TestGood/gone|TestGood", []string{"example.test/a/good"}, holds, 1},
		{"folders with no package", "", []string{"example.test/a/gone/..."}, partial, 0},
		{"a folder whose tests wait", "", []string{"example.test/a/internal/legacy/test/contract/docker"}, holds, 0},
		{"a package that is not there", "", []string{"example.test/a/gone"}, stopped, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			v := judgeTests(t.Context(), planted, asked{pattern: test.pattern, packages: test.packages})
			if v.code() != test.want || v.read != test.read {
				t.Errorf("ended with %d and read %d: %+v", v.code(), v.read, v)
			}
		})
	}
}

// TestTheTestsRunWhereTheyAreAskedTo: with its flags, its environment and its limit,
// and only what waits there may skip.
func TestTheTestsRunWhereTheyAreAskedTo(t *testing.T) {
	t.Parallel()
	const folder = "internal/legacy/test/contract/docker"
	planted := plant(t, map[string]string{
		"go.mod":             "module example.test/a\n\ngo 1.25\n",
		folder + "/with.go":  "//go:build engine\n\npackage a\n\nconst Built = \"with it\"\n",
		folder + "/plain.go": "//go:build !engine\n\npackage a\n\nconst Built = \"plain\"\n",
		folder + "/a_test.go": "package a\n\nimport (\n\t\"flag\"\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestGood(t *testing.T) {}\n\n" +
			"func TestSkips(t *testing.T) { t.Skip(Built, os.Getenv(\"DOCKER_HOST\"), flag.Lookup(\"test.timeout\").Value) }\n",
	})
	engine := where{flags: []string{"-tags=engine"}, environment: []string{"DOCKER_HOST=unix:///an/engine.sock"}, whole: 7 * time.Minute}
	v := planted.tested(t.Context(), asked{}, engine)
	same(t, v.left, folder+"/a_test.go:11: TestSkips was skipped: with it unix:///an/engine.sock 7m0s")
	if v.code() != partial || v.read != 1 || len(v.waits) > 0 {
		t.Errorf("ended with %d and read %d: %+v", v.code(), v.read, v)
	}
	engine.waiting = map[string]string{folder: "an engine"}
	if v = planted.tested(t.Context(), asked{}, engine); v.code() != holds || len(v.left) > 0 {
		t.Errorf("ended with %d and left %q", v.code(), v.left)
	}
	same(t, v.waits, "1 tests of "+folder+", which need an engine")
}

// TestATagSaysWhichTestsThereAre, or one that it brings never runs and nobody says so.
func TestATagSaysWhichTestsThereAre(t *testing.T) {
	t.Parallel()
	planted := plant(t, map[string]string{
		"go.mod": "module example.test/a\n\ngo 1.25\n",
		"a/with_test.go": "//go:build engine && !cgo\n\npackage a\n\nimport \"testing\"\n\n" +
			"func TestMain(m *testing.M) {} // it runs none\n\nfunc TestWith(t *testing.T) {}\n",
		"a/plain_test.go": "//go:build !engine || cgo\n\npackage a\n\nimport \"testing\"\n\nfunc TestPlain(t *testing.T) {}\n",
	})
	v := planted.tested(t.Context(), asked{}, where{flags: []string{"-tags=engine"}, environment: []string{"CGO_ENABLED=0"}, whole: testLimit})
	same(t, v.left, "a: 1 tests never ran: TestWith")
	if v.code() != partial {
		t.Errorf("ended with %d: %+v", v.code(), v)
	}
}

func TestACallThatIsCutNamesWhatRan(t *testing.T) {
	t.Parallel()
	began, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer began.Close()
	planted := plant(t, map[string]string{
		"go.mod": "module example.test/a\n\ngo 1.25\n",
		// What it prints is more than a pipe holds, so go test has read by then
		// that the test began.
		"a_test.go": "package a\n\nimport (\n\t\"net\"\n\t\"os\"\n\t\"strings\"\n\t\"testing\"\n)\n\n" +
			"func TestHangs(t *testing.T) { _, _ = os.Stdout.WriteString(strings.Repeat(\"x\", 1<<20)); " +
			"_, _ = net.Dial(\"tcp\", \"" + began.Addr().String() + "\"); select {} }\n",
	})
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	go func() {
		if one, err := began.Accept(); err == nil {
			one.Close()
			cancel(errors.New("a person stopped it"))
		}
	}()
	v := judgeTests(ctx, planted, asked{})
	if v.code() != stopped || !strings.Contains(v.err.Error(), "a person stopped it") ||
		!strings.Contains(v.err.Error(), "had not ended: example.test/a TestHangs") {
		t.Errorf("ended with %d: %v", v.code(), v.err)
	}
}

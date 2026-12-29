// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"slices"
	"testing"
)

const goMod = "module example.test/a\n\ngo 1.25\n"

// Each package ends in a way of its own. What failed is told at its line, with all that it
// said, and what did not run is told too. The last one holds only when nothing that a
// person has set reaches the tests.
func TestEachWayInWhichATestEnds(t *testing.T) {
	const head = "package a\n\nimport (\n\t\"flag\"\n\t\"os\"\n\t\"testing\"\n)\n\nvar _, _ = flag.Lookup, os.Exit\n\n"
	const waits = "test/contract/engine"
	planted := plant(t, map[string]string{
		"go.mod": goMod,
		"bad/a_test.go": head + "func TestBad(t *testing.T) {\n\tt.Log(\"it answered 503\")\n\tt.Error(\"no start\\nof it\")\n" +
			"\tt.Run(\"in\", func(t *testing.T) { t.Error(\"it is 2\") })\n}\n",
		"exits/a_test.go":    head + "func TestExits(t *testing.T) { os.Exit(3) }\n",
		"late/a_test.go":     head + "func TestMain(m *testing.M) { m.Run(); os.Exit(1) }\n\nfunc TestGood(t *testing.T) {}\n",
		"none/a_test.go":     head + "func TestMain(m *testing.M) { os.Exit(0) }\n\nfunc TestNever(t *testing.T) {}\n",
		"panics/a_test.go":   head + "func TestPanics(t *testing.T) {\n\tt.Error(\"first\")\n\tpanic(\"no way\")\n}\n",
		"races/a_test.go":    head + "func TestRaces(t *testing.T) {\n\tx, done := 0, make(chan bool)\n\tgo func() { x++; close(done) }(); x++\n\t<-done\n}\n",
		"skips/a_test.go":    head + "func TestSkips(t *testing.T) { t.Skip(\"no reason\") }\n",
		"types/a_test.go":    head + "func TestTypes(t *testing.T) { var _ int = \"x\" }\n",
		waits + "/a_test.go": head + "func TestWaits(t *testing.T) { t.Skip(\"no Docker\") }\n",
		"with/a_test.go": head + "func TestWith(t *testing.T) {\n\tif os.Getenv(\"RUNPOOL_DOCKER_CONTRACT\") != \"\" || os.Getenv(\"DOCKER_HOST\") != \"unix:///nowhere/docker.sock\" ||\n" +
			"\t\tos.Getenv(\"GOPROXY\") != \"off\" || flag.Lookup(\"test.short\").Value.String() != \"false\" {\n\t\tt.Error(os.Environ())\n\t}\n}\n",
	})
	t.Setenv("RUNPOOL_DOCKER_CONTRACT", "1")
	t.Setenv("DOCKER_HOST", "unix:///var/run/docker.sock")
	t.Setenv("GOFLAGS", "-short")
	v := judged(t, planted, "test")
	if v.err != nil || v.code() != broken {
		t.Fatalf("ended with %d: %v", v.code(), v.err)
	}
	got := shown(v.problems)
	slices.Sort(got)
	same(t, got,
		"bad/a_test.go:13: TestBad: no start",
		"bad/a_test.go:14: TestBad/in: it is 2",
		"exits/a_test.go:11: TestExits: the program of its package ended while it ran",
		"late: the package failed, and no test of it did",
		"panics/a_test.go:12: TestPanics: first",
		"panics/a_test.go:13: TestPanics: panic: no way [recovered, repanicked]",
		"races/a_test.go:13: TestRaces: a data race",
		"types/a_test.go:11: cannot use \"x\" (untyped string constant) as int value in variable declaration")
	slices.Sort(v.left)
	same(t, v.left, "none: 1 tests never ran: TestNever", "skips/a_test.go:11: TestSkips was skipped: no reason")
	same(t, v.waits, "1 tests of "+waits+", which need a Docker host")
	for _, p := range v.problems {
		if p.what == "TestBad: no start" {
			same(t, p.detail, "        of it", "    "+planted.path("bad/a_test.go")+":12: it answered 503")
		}
	}
}

// go test passes when a pattern finds nothing. The call does not.
func TestACallForSomeTests(t *testing.T) {
	const head = "package a\n\nimport \"testing\"\n\n"
	planted := plant(t, map[string]string{"go.mod": goMod,
		"good/a_test.go": head + "func TestGood(t *testing.T) {}\n",
		"bad/a_test.go":  head + "func TestBad(t *testing.T) { t.Run(\"in\", func(t *testing.T) { t.Error(1) }) }\n"})
	for _, test := range []struct {
		pattern, folder string
		want            code
		read            int
	}{
		{"TestGood", "good", holds, 1},
		{"TestGone", "good", partial, 0},
		{"TestBad/in", "bad", broken, 1},
		{"TestGood/gone", "good", partial, 0},
		{"", "gone/...", partial, 0},
		{"", "gone", stopped, 0},
	} {
		v := judgeTests(t.Context(), planted, asked{pattern: test.pattern, packages: []string{"example.test/a/" + test.folder}})
		if v.code() != test.want || v.read != test.read {
			t.Errorf("%q in %s ended with %d and read %d: %+v", test.pattern, test.folder, v.code(), v.read, v)
		}
	}
}

// The tests of another module run with the rest, also when the call names all below a
// folder, or alone when it names their package, and are told by their place from the root.
func TestATestOfAnotherModule(t *testing.T) {
	const head = "package a\n\nimport \"testing\"\n\n"
	planted := plant(t, map[string]string{"go.mod": goMod, "b/go.mod": "module example.test/b\n\ngo 1.25\n",
		"a_test.go":     head + "func TestGood(t *testing.T) {}\n",
		"b/c/a_test.go": head + "func TestBad(t *testing.T) { t.Error(1) }\n",
		"b/d/a_test.go": head + "func TestTypes(t *testing.T) { var _ int = \"x\" }\n"})
	const bad, types = "b/c/a_test.go:5: TestBad: 1", "b/d/a_test.go:5: cannot use \"x\" (untyped string constant) as int value in variable declaration"
	for call, want := range map[string][]string{"": {bad, types}, "b/c": {bad}, "...": {bad, types}} {
		var ask asked
		if call != "" {
			ask.packages = []string{planted.path(call)}
		}
		v := judgeTests(t.Context(), planted, ask)
		got := shown(v.problems)
		slices.Sort(got)
		same(t, got, want...)
		if v.read != len(want) { // TestGood runs with all of them, and TestTypes never
			t.Errorf("of %q it read %d", call, v.read)
		}
	}
}

// With a tag a package has other files, and a test that one of them brings and that never
// ran is told.
func TestATagSaysWhichTestsThereAre(t *testing.T) {
	const imports = "\n\npackage a\n\nimport \"testing\"\n\n"
	planted := plant(t, map[string]string{"go.mod": goMod,
		"a/with_test.go":  "//go:build engine" + imports + "func TestMain(m *testing.M) {} // it runs none\n\nfunc TestWith(t *testing.T) {}\n",
		"a/plain_test.go": "//go:build !engine" + imports + "func TestPlain(t *testing.T) {}\n"})
	v := planted.tested(t.Context(), asked{}, where{flags: []string{"-tags=engine"}, whole: testLimit})
	same(t, v.left, "a: 1 tests never ran: TestWith")
	if v.code() != partial {
		t.Errorf("ended with %d: %+v", v.code(), v)
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"slices"
	"strings"
	"testing"
)

// withDetail gives all that the problems say.
func withDetail(problems []problem) (all string) {
	for _, p := range problems {
		all += p.what + "\n" + strings.Join(p.detail, "\n") + "\n"
	}
	return all
}

// A test that has an error says more: what crashed after it, an error whose text
// begins on the next line, and its log. None of it may be lost.
func TestAFailingTestLosesNothingThatItSaid(t *testing.T) {
	t.Parallel()
	const head = "package a\n\nimport \"testing\"\n\n"
	planted := plant(t, map[string]string{
		"go.mod":           "module example.test/a\n\ngo 1.25\n",
		"logs/a_test.go":   head + "func TestLogs(t *testing.T) {\n\tt.Log(\"it answered 503\")\n\tprintln(\"a program\")\n\tt.Error(\"no start\")\n}\n",
		"next/a_test.go":   head + "func TestNext(t *testing.T) {\n\tt.Error(\"\\ngot 1\")\n\tt.Error(\"second\\nof two\")\n}\n",
		"panics/a_test.go": head + "func TestPanics(t *testing.T) {\n\tt.Error(\"first\")\n\tpanic(\"no way\")\n}\n",
		"races/a_test.go": head + "func TestRaces(t *testing.T) {\n\tx, done := 0, make(chan bool)\n\tgo func() { x++; close(done) }()\n\tx++\n\t<-done\n" +
			"\tt.Error(\"first\")\n}\n",
	})
	v := judgeTests(t.Context(), planted, asked{})
	if v.err != nil {
		t.Fatal(v.err)
	}
	got := shown(v.problems)
	slices.Sort(got)
	same(t, got,
		"logs/a_test.go:8: TestLogs: no start",
		"next/a_test.go:7: TestNext: second",
		"panics/a_test.go:6: TestPanics: first",
		"panics/a_test.go:7: TestPanics: panic: no way [recovered, repanicked]",
		"races/a_test.go:10: TestRaces: first",
		"races/a_test.go:7: TestRaces: a data race")
	all := withDetail(v.problems)
	for _, want := range []string{"it answered 503", "a program", "got 1", "of two"} {
		if !strings.Contains(all, want) {
			t.Errorf("%q is lost:\n%s", want, all)
		}
	}
}

// A package may end before its tests do, or fail when each of them passed.
func TestAPackageThatEndsByItself(t *testing.T) {
	t.Parallel()
	head := "package a\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n"
	planted := plant(t, map[string]string{
		"go.mod":         "module example.test/a\n\ngo 1.25\n",
		"none/a_test.go": head + "func TestMain(m *testing.M) { os.Exit(0) }\n\nfunc TestNever(t *testing.T) {}\n",
		"late/a_test.go": head + "func TestMain(m *testing.M) { m.Run(); os.Exit(1) }\n\nfunc TestGood(t *testing.T) {}\n",
		"both/a_test.go": head + "func TestWaits(t *testing.T) { t.Parallel(); os.Exit(3) }\n\nfunc TestHolds(t *testing.T) { t.Parallel(); select {} }\n",
	})
	v := judgeTests(t.Context(), planted, asked{})
	if v.err != nil {
		t.Fatal(v.err)
	}
	got := shown(v.problems)
	if len(got) < 2 || !slices.Contains(got, "late: the package failed, and no test of it did") ||
		!slices.Contains(got, "both/a_test.go:8: TestWaits: the program of its package ended while it ran") {
		t.Errorf("the problems are %q", got)
	}
	if !slices.Contains(v.left, "none: 1 tests never ran: TestNever") {
		t.Errorf("what is left is %q", v.left)
	}
}

// go test holds back the end of a subtest that ran beside others, and a call
// that is cut never gets it.
func TestTheStreamOfACallThatIsCut(t *testing.T) {
	planted := plant(t, map[string]string{"a_test.go": ""})
	suites := map[string]suite{"p": {folder: ".", tests: map[string]place{"TestP": {"a_test.go", 3}, "TestLater": {"a_test.go", 9}, "TestWaits": {"a_test.go", 11}}}}
	s, err := readStream(`{"Action":"run","Package":"p","Test":"TestP"}
{"Action":"run","Package":"p","Test":"TestP/ended"}
{"Action":"pause","Package":"p","Test":"TestP/ended"}
{"Action":"run","Package":"p","Test":"TestP/hangs"}
{"Action":"pause","Package":"p","Test":"TestP/hangs"}
{"Action":"cont","Package":"p","Test":"TestP/ended"}
{"Action":"cont","Package":"p","Test":"TestP/hangs"}
{"Action":"output","Package":"p","Test":"TestP/hangs","Output":"--- PASS: TestP/hangs (0.00s)\\n"}
{"Action":"run","Package":"p","Test":"TestWaits"}
{"Action":"pause","Package":"p","Test":"TestWaits"}
{"Action":"output","Package":"p","Test":"TestP/ended","Output":"--- PASS: TestP/ended (0.00s)\\n","OutputType":"frame"}
{"Action":"out`)
	if err != nil {
		t.Fatal(err)
	}
	same(t, s.running(), "p TestP/hangs")
	if v := s.judge(planted, suites, waiting, "", true); len(v.problems) > 0 || len(v.left) > 0 {
		t.Errorf("a call that was cut says %+v", v)
	}
	v := s.judge(planted, suites, waiting, "", false)
	same(t, shown(v.problems), "a_test.go:3: TestP/hangs: the program of its package ended while it ran")
	same(t, v.left, ".: 2 tests never ran: TestLater, TestWaits")
}

// go test gives this for each package when CC names no compiler.
func TestAMissingCompilerIsNoFaultOfTheTree(t *testing.T) {
	s, err := readStream(`{"ImportPath":"runtime/cgo","Action":"build-output","Output":"# runtime/cgo\\n"}
{"ImportPath":"runtime/cgo","Action":"build-output","Output":"cgo: C compiler \"gcc\" not found\\n"}
{"ImportPath":"runtime/cgo","Action":"build-fail"}
{"Action":"start","Package":"p"}
{"Action":"fail","Package":"p","Elapsed":0,"FailedBuild":"runtime/cgo"}`)
	if err != nil || !s.lacksCompiler() {
		t.Errorf("it is not known: %v", err)
	}
}

// What a test is run with decides what it may pass with.
func TestHowATestIsRun(t *testing.T) {
	t.Setenv("RUNPOOL_DOCKER_CONTRACT", "1")
	t.Setenv("DOCKER_HOST", "unix:///var/run/docker.sock")
	t.Setenv("GOFLAGS", "-short")
	planted := plant(t, map[string]string{
		"go.mod": "module example.test/a\n\ngo 1.25\n",
		"b/a_test.go": "package b\n\nimport (\n\t\"flag\"\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestRun(t *testing.T) {\n" +
			"\tfor _, name := range []string{\"RUNPOOL_DOCKER_CONTRACT\", \"DOCKER_HOST\", \"GOPROXY\", \"GOWORK\"} {\n" +
			"\t\tt.Errorf(\"%s=%s\", name, os.Getenv(name))\n\t}\n" +
			"\tfor _, name := range []string{\"test.count\", \"test.short\", \"test.shuffle\", \"test.timeout\"} {\n" +
			"\t\tt.Errorf(\"%s=%s\", name, flag.Lookup(name).Value)\n\t}\n}\n",
	})
	t.Chdir(planted.path("b"))
	v := judgeTests(t.Context(), planted, asked{packages: []string{"."}})
	same(t, shown(v.problems),
		"b/a_test.go:11: TestRun: RUNPOOL_DOCKER_CONTRACT=",
		"b/a_test.go:11: TestRun: DOCKER_HOST=unix:///nowhere/docker.sock",
		"b/a_test.go:11: TestRun: GOPROXY=off",
		"b/a_test.go:11: TestRun: GOWORK=off",
		"b/a_test.go:14: TestRun: test.count=1",
		"b/a_test.go:14: TestRun: test.short=false",
		"b/a_test.go:14: TestRun: test.shuffle=on",
		"b/a_test.go:14: TestRun: test.timeout=4m0s")
}

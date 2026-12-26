// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/check/faults"
)

// small is a program whose tests see one of its two halves.
func small(t *testing.T) *tree {
	const test = "package a\n\nimport \"testing\"\n\n"
	return plant(t, map[string]string{
		"go.mod": "module example.test/a\n\ngo 1.25\n",
		"a/a.go": "package a\n\nconst Of = 2\n\nfunc Half(n int) (half int, err error) {\n\thalf = n / Of\n\treturn half, nil\n}\n\n" +
			"type Door struct{ Open bool }\n\nfunc (d *Door) Close() { d.Open = false }\n\n" +
			"func Rest(n int) int { return n % Of }\n",
		"a/a_test.go": strings.Replace(test, "\"testing\"", "(\n\t\"os\"\n\t\"testing\"\n)", 1) +
			"func TestDocker(t *testing.T) {\n\tif half, _ := Half(4); half != 2 || os.Getenv(\"DOCKER_HOST\") != \"" +
			strings.TrimPrefix(nowhere[0], "DOCKER_HOST=") + "\" {\n\t\tt.Error(half)\n\t}\n}\n\nfunc TestHalf(t *testing.T) {\n\tt.Run(\"of four\", func(t *testing.T) {\n" +
			"\t\tif half, _ := Half(4); half != 2 {\n\t\t\tt.Error(half)\n\t\t}\n\t})\n\tt.Run(\"of zero\", func(t *testing.T) { _, _ = Half(0) })\n" +
			"\tt.Run(\"of zero and two\", func(t *testing.T) {\n\t\tif half, _ := Half(2); half != 1 {\n\t\t\tt.Error(half)\n\t\t}\n\t})\n}\n\n" +
			"func TestClose(t *testing.T) {\n\td := Door{true}\n\td.Close()\n\tif d.Open {\n\t\tt.Error(\"it is open\")\n\t}\n}\n\n" +
			"func TestFails(t *testing.T) { t.Error(Rest(3)) }\n\nfunc TestSkips(t *testing.T) { t.Skip(Rest(3)) }\n",
		"whole/whole_test.go": strings.Replace(test, "\"testing\"", "(\n\t\"testing\"\n\n\t\"example.test/a/a\"\n)", 1) +
			"func TestRest(t *testing.T) {\n\tif a.Rest(3) != 1 {\n\t\tt.Error(\"of three\")\n\t}\n}\n",
		"b/b.go":      "package a\n\nfunc One() int { return 1 }\n",
		"b/b_test.go": test + "func TestOne(t *testing.T) {\n\tif One() != 1 {\n\t\tt.Error(\"it is not\")\n\t}\n}\n",
		"c/c.go":      "package c\n\nfunc Two() int { return 2 }\n",
	})
}

// wrong is a fault of the small program, by what differs from the first of them.
func wrong(name string, change func(*faults.Fault)) faults.Fault {
	f := faults.Fault{Name: name, File: "a/a.go", Old: "half = n / Of", New: "half = n", Test: "TestHalf/of_four"}
	if change != nil {
		change(&f)
	}
	return f
}

// given is any computer, with another limit for the test of a fault.
func given(each time.Duration) where {
	w := anywhere
	w.each = each
	return w
}

func TestEachWayInWhichAFaultPasses(t *testing.T) {
	t.Setenv("DOCKER_HOST", "unix:///var/run/docker.sock") // of a computer that has it
	list := []faults.Fault{
		wrong("a value", nil),
		wrong("with no Docker", func(f *faults.Fault) { f.Test = "TestDocker" }),
		wrong("no value", func(f *faults.Fault) { f.Old, f.New, f.Test = "d.Open = false", "", "TestClose" }),
		wrong("in another folder", func(f *faults.Fault) { f.Old, f.New, f.Test, f.In = "n % Of", "n", "TestRest", "whole" }),
		wrong("blind", func(f *faults.Fault) { f.Test = "TestHalf/of_zero" }),
		wrong("gone", func(f *faults.Fault) { f.Old = "half = n / 3" }),
		wrong("empty", func(f *faults.Fault) { f.Old = "" }),
		wrong("twice", func(f *faults.Fault) { f.Old = "half" }),
		wrong("no change", func(f *faults.Fault) { f.New = f.Old }),
		wrong("outside", func(f *faults.Fault) { f.Old, f.New = "Of = 2", "Of = 3" }),
		wrong("no file", func(f *faults.Fault) { f.File = "a/c.go" }),
		wrong("no test", func(f *faults.Fault) { f.Test = "TestGone" }),
		wrong("no subtest", func(f *faults.Fault) { f.Test = "TestHalf/of_five" }),
		wrong("no test file", func(f *faults.Fault) { f.File, f.Old, f.New = "c/c.go", "return 2", "return 1" }),
		wrong("no word", func(f *faults.Fault) { f.New = "go func() { panic(n) }(); select {}" }),
		wrong("a test that fails", func(f *faults.Fault) { f.Test = "TestFails" }),
		wrong("a test that skips", func(f *faults.Fault) { f.Test = "TestSkips" }),
		wrong("a value", nil),
	}
	v := refused(t.Context(), small(t), list, given(time.Minute))
	if v.err != nil {
		t.Fatal(v.err)
	}
	got := shown(v.problems)
	slices.Sort(got)
	same(t, got,
		"a/a.go: the fault “a value”: the list has it twice",
		"a/a.go: the fault “empty”: its old text is gone",
		"a/a.go: the fault “gone”: its old text is gone",
		"a/a.go: the fault “no change”: it changes nothing",
		"a/a.go: the fault “twice”: its old text is there 3 times",
		"a/a.go:3: the fault “outside”: its old text is not inside one function",
		"a/a.go:6: the fault “a test that fails”: TestFails does not pass without it",
		"a/a.go:6: the fault “a test that skips”: TestSkips does not pass without it",
		"a/a.go:6: the fault “blind”: TestHalf/of_zero passes with it",
		"a/a.go:6: the fault “no subtest”: there is no test TestHalf/of_five in a",
		"a/a.go:6: the fault “no test”: there is no test TestGone in a",
		"a/a.go:6: the fault “no word”: TestHalf/of_four does not say that it fails with it: its program ended with 2",
		"a/c.go: the fault “no file”: its file is gone",
		"c/c.go:3: the fault “no test file”: there is no test TestHalf/of_four in c")
	if v.read != 6 { // the four that are refused and the two that are not
		t.Errorf("it judged %d", v.read)
	}
}

// TestAFaultThatDoesNotCompile stops the tests of its package, and of no other.
func TestAFaultThatDoesNotCompile(t *testing.T) {
	t.Parallel()
	list := []faults.Fault{
		wrong("a value", nil),
		wrong("no name", func(f *faults.Fault) { f.New = "half = m" }),
		{Name: "elsewhere", File: "b/b.go", Old: "return 1", New: "return 2", Test: "TestOne"},
		{Name: "elsewhere too", File: "b/b.go", Old: "return 1", New: "return 2", Test: "TestTwo"},
	}
	v := refused(t.Context(), small(t), list, given(time.Minute))
	if v.err != nil {
		t.Fatal(v.err)
	}
	got := shown(v.problems)
	slices.Sort(got)
	same(t, got,
		"a/a.go:6: the fault “no name”: it does not compile: undefined: m",
		"b/b.go:3: the fault “elsewhere too”: there is no test TestTwo in b")
	same(t, v.left, "2 faults of a, which does not build")
	if v.read != 1 {
		t.Errorf("it judged %d", v.read)
	}
}

// TestATestThatHangsRefusesNothing, since a tree with that fault would take the
// whole limit of the tests to say so.
func TestATestThatHangsRefusesNothing(t *testing.T) {
	t.Parallel()
	hangs := wrong("for ever", func(f *faults.Fault) { f.New = "select {}" })
	v := refused(t.Context(), small(t), []faults.Fault{hangs}, given(time.Second))
	same(t, shown(v.problems),
		"a/a.go:6: the fault “for ever”: TestHalf/of_four does not end with it, and a test has to fail by itself")
}

// TestTestsThatBreakOffAreNotTakenForTestsThatAreGone, whatever ends them: the
// test of the first fault passed, and those of the others had no turn. What a
// test prints is not the word of its program, and hides no line of it.
func TestTestsThatBreakOffAreNotTakenForTestsThatAreGone(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, ends, code, says string }{
		{"by a panic", `fmt.Print("a word"); go func() { panic("a late answer") }(); select {}`, "2", "panic: a late answer"},
		{"by an exit", `fmt.Println("PASS"); os.Exit(1)`, "1", "PASS"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			planted := plant(t, map[string]string{
				"go.mod": "module example.test/a\n\ngo 1.25\n",
				"a/a.go": "package a\n\nfunc One() int { return 1 }\n",
				"a/a_test.go": "package a\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"testing\"\n)\n\nvar _, _ = fmt.Sprint(), os.Args\n\n" +
					"func TestOne(t *testing.T) {\n\tif One() != 1 {\n\t\tt.Error(\"it is not\")\n\t}\n}\n\n" +
					"func TestBreaks(t *testing.T) { " + test.ends + " }\n\nfunc TestLast(t *testing.T) { TestOne(t) }\n",
			})
			var list []faults.Fault
			for _, name := range []string{"TestOne", "TestBreaks", "TestLast"} {
				list = append(list, faults.Fault{Name: "of " + name, File: "a/a.go", Old: "return 1", New: "return 2", Test: name})
			}
			v := refused(t.Context(), planted, list, given(time.Minute))
			same(t, shown(v.problems), "a: its tests broke off with no fault, and 3 faults are not judged: the program ended with "+test.code)
			if v.read != 0 || len(v.problems) != 1 || !slices.Contains(v.problems[0].detail, "=== RUN   TestBreaks") ||
				!slices.Contains(v.problems[0].detail, test.says) {
				t.Errorf("it judged %d and says %+v", v.read, v.problems)
			}
		})
	}
}

// TestTwoPackagesOfOneNameAreJudged, and what one of them has wrong hides nothing
// of the other.
func TestTwoPackagesOfOneNameAreJudged(t *testing.T) {
	t.Parallel()
	const code, test = "package a\n\nfunc One() int { return 1 }\n",
		"package a\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) {\n\tif One() != 1 {\n\t\tt.Error(\"it is not\")\n\t}\n}\n"
	const first, second = "a/a.go:3: the fault “of a/a.go”: it does not compile: undefined: no",
		"other/a/a.go:3: the fault “of other/a/a.go”: it does not compile: undefined: no"
	for _, c := range []struct {
		name, first, second string // what each one is with its fault
		asks                string // what the test of the second one calls
		read                int
		says                []string
		unknown             string // why nothing is judged
	}{
		{"both compile", "return 2", "return 2", "One()", 2, nil, "<nil>"},
		{"one does not", "return 2", "return no", "One()", 1, []string{second}, "<nil>"},
		{"neither does", "return no", "return no", "One()", 0, []string{first, second}, "<nil>"},
		{"nor does the other test", "return no", "return 2", "Two()", 0, []string{first}, "<nil>"},
		{"one test does not by itself", "return 2", "return 2", "Two()", 0, nil, "undefined: Two"},
	} {
		t.Run(c.name, func(t *testing.T) {
			planted := plant(t, map[string]string{
				"go.mod": "module example.test/a\n\ngo 1.25\n", "a/a.go": code, "a/a_test.go": test,
				"other/a/a.go": code, "other/a/a_test.go": strings.Replace(test, "One()", c.asks, 1),
			})
			var list []faults.Fault
			for file, becomes := range map[string]string{"a/a.go": c.first, "other/a/a.go": c.second} {
				list = append(list, faults.Fault{Name: "of " + file, File: file, Old: "return 1", New: becomes, Test: "TestOne"})
			}
			v := refused(t.Context(), planted, list, given(time.Minute))
			got := shown(v.problems)
			slices.Sort(got)
			if same(t, got, c.says...); !strings.Contains(fmt.Sprint(v.err), c.unknown) || v.read != c.read {
				t.Errorf("it judged %d: %v", v.read, v.err)
			}
		})
	}
}

// TestATestWhoseParentEndedFirstIsNotGone, and what a test prints is not taken
// for the word with which it ended.
func TestATestWhoseParentEndedFirstIsNotGone(t *testing.T) {
	t.Parallel()
	planted := plant(t, map[string]string{
		"go.mod": "module example.test/a\n\ngo 1.25\n",
		"a/a.go": "package a\n\nfunc One() int { return 1 }\n",
		"a/a_test.go": "package a\n\nimport (\n\t\"fmt\"\n\t\"testing\"\n)\n\n" +
			"func TestOne(t *testing.T) {\n\tfmt.Print(\"--- FAIL: TestOne (\")\n\tif One() != 1 {\n\t\tt.Error(\"it is not\")\n\t}\n}\n\n" +
			"func TestFails(t *testing.T) {\n\tt.Fatal(\"too soon\")\n\tt.Run(\"one\", TestOne)\n}\n\n" +
			"func TestSkips(t *testing.T) {\n\tt.Skip(\"not here\")\n\tt.Run(\"one\", TestOne)\n}\n",
	})
	var list []faults.Fault
	for _, name := range []string{"TestOne", "TestOne/one", "TestFails/one", "TestSkips/one/deep"} {
		list = append(list, faults.Fault{Name: "of " + name, File: "a/a.go", Old: "return 1", New: "return 2", Test: name})
	}
	v := refused(t.Context(), planted, list, given(time.Minute))
	same(t, shown(v.problems),
		"a/a.go:3: the fault “of TestOne/one”: there is no test TestOne/one in a",
		"a/a.go:3: the fault “of TestFails/one”: TestFails/one does not pass without it",
		"a/a.go:3: the fault “of TestSkips/one/deep”: TestSkips/one/deep does not pass without it")
	if v.read != 1 {
		t.Errorf("it judged %d", v.read)
	}
}

// TestAListThatIsCutIsNotJudged, whichever of the two runs of a test is the one
// that had not ended.
func TestAListThatIsCutIsNotJudged(t *testing.T) {
	t.Parallel()
	began, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer began.Close()
	hangs := `call, _ := net.Dial("tcp", "` + began.Addr().String() + `"); _, err := call.Read(make([]byte, 1)); return err`
	for _, test := range []struct{ name, is, becomes string }{
		{"with its fault", "return nil", hangs}, {"with none", hangs, "return nil"},
	} {
		t.Run(test.name, func(t *testing.T) {
			planted := plant(t, map[string]string{
				"go.mod":      "module example.test/a\n\ngo 1.25\n",
				"a/a.go":      "package a\n\nimport \"net\"\n\nvar Call net.Conn\n\nfunc Ask() error { " + test.is + " }\n",
				"a/a_test.go": "package a\n\nimport \"testing\"\n\nfunc TestAsk(t *testing.T) {\n\tif err := Ask(); err != nil {\n\t\tt.Error(err)\n\t}\n}\n",
			})
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			go func() {
				if one, err := began.Accept(); err == nil {
					cancel(errors.New("a person stopped it"))
					one.Close()
				}
			}()
			v := refused(ctx, planted, []faults.Fault{{Name: "it is cut", File: "a/a.go", Old: test.is, New: test.becomes, Test: "TestAsk"}}, given(time.Minute))
			if v.code() != stopped || v.read != 0 || !strings.Contains(v.err.Error(), "a person stopped it") {
				t.Errorf("it judged %d and ended with %d: %v", v.read, v.code(), v.err)
			}
		})
	}
}

// TestACallThatIsCutBeforeItsProgramsAreThereJudgesNothing, and says who cut it.
func TestACallThatIsCutBeforeItsProgramsAreThereJudgesNothing(t *testing.T) {
	t.Parallel()
	ctx, cut := context.WithCancelCause(t.Context())
	cut(errors.New("a person stopped it"))
	v := refused(ctx, small(t), []faults.Fault{wrong("a value", nil)}, given(time.Minute))
	if v.code() != stopped || len(v.problems) > 0 || !strings.Contains(fmt.Sprint(v.err), "a person stopped it") {
		t.Errorf("it ended with %d: %v %q", v.code(), v.err, shown(v.problems))
	}
}

// TestWhatNeedsAnEngineIsSaid, since no fault of that list is judged here.
func TestWhatNeedsAnEngineIsSaid(t *testing.T) {
	list, engine := faults.List, faults.Engine
	t.Cleanup(func() { faults.List, faults.Engine = list, engine })
	faults.List, faults.Engine = nil, []faults.Fault{wrong("a value", nil)}
	same(t, judgeFaults(t.Context(), small(t), asked{}).waits, "1 faults, which need a Docker host")
}

// TestAFaultOfAnotherSystemWaits, and one of this system does not. Each has an
// old text that is gone, so that the one that is judged is told with no build.
func TestAFaultOfAnotherSystemWaits(t *testing.T) {
	other := systems[0]
	if other == runtime.GOOS {
		other = systems[1]
	}
	of := func(system string) faults.Fault {
		return wrong("of "+system, func(f *faults.Fault) { f.Old, f.System = "gone", system })
	}
	list, engine := faults.List, faults.Engine
	t.Cleanup(func() { faults.List, faults.Engine = list, engine })
	faults.Engine = nil
	faults.List = []faults.Fault{of(runtime.GOOS), of(other), of(other), of("Linux")}
	v := judgeFaults(t.Context(), small(t), asked{})
	same(t, v.waits, "2 faults, which need "+other)
	same(t, shown(v.problems),
		"a/a.go: the fault “of "+runtime.GOOS+"”: its old text is gone",
		"a/a.go: the fault “of Linux”: no machine of GitHub has the system \"Linux\"")
}

// runsIn is a program with one fault, whose test looks at it in that place alone:
// with its tag, its Docker, which comes first, and its two limits.
func runsIn(t *testing.T, tag string, w where) (*tree, []faults.Fault) {
	return plant(t, map[string]string{
		"go.mod": "module example.test/a\n\ngo 1.25\n",
		"a/a.go": "package a\n\nfunc One() int { return 1 }\n",
		"a/a_test.go": "//go:build " + tag + "\n\npackage a\n\nimport (\n\t\"flag\"\n\t\"os\"\n\t\"testing\"\n)\n\n" +
			"func TestOne(t *testing.T) {\n\tlimit := \"" + w.whole.String() + "\"\n\tif os.Getenv(\"" + chosen + "\") != \"\" {\n\t\tlimit = \"" + w.each.String() + "\"\n\t}\n" +
			"\tif flag.Lookup(\"test.timeout\").Value.String() != limit || \"DOCKER_HOST=\"+os.Getenv(\"DOCKER_HOST\") != \"" + w.environment[0] + "\" {\n\t\tt.Skip()\n\t}\n" +
			"\tif One() != 1 {\n\t\tt.Error(\"it is not\")\n\t}\n}\n",
	}), []faults.Fault{{Name: "another", File: "a/a.go", Old: "return 1", New: "return 2", Test: "TestOne"}}
}

// TestAFaultIsJudgedWhereItsTestRuns: with the flags and the environment of the
// place, in the build and in the run, and with its two limits.
func TestAFaultIsJudgedWhereItsTestRuns(t *testing.T) {
	t.Parallel()
	engine := where{flags: []string{"-tags=engine"}, environment: []string{"DOCKER_HOST=unix:///an/engine.sock", "CGO_ENABLED=0"},
		whole: 7 * time.Minute, each: 3 * time.Minute}
	planted, list := runsIn(t, "engine && !cgo", engine)
	if v := refused(t.Context(), planted, list, engine); v.code() != holds || v.read != 1 {
		t.Errorf("it judged %d and ended with %d: %v %q", v.read, v.code(), v.err, shown(v.problems))
	}
}

// TestTheListIsJudgedWhereTheTestsRun, which is on any computer.
func TestTheListIsJudgedWhereTheTestsRun(t *testing.T) {
	t.Setenv("DOCKER_HOST", "unix:///var/run/docker.sock") // of a computer that has it
	list := faults.List
	t.Cleanup(func() { faults.List = list })
	var planted *tree
	planted, faults.List = runsIn(t, "race", anywhere)
	if v := judgeFaults(t.Context(), planted, asked{}); v.code() != holds || v.read != 1 {
		t.Errorf("it judged %d and ended with %d: %v %q", v.read, v.code(), v.err, shown(v.problems))
	}
}

// TestTheTreeIsNotTouched: a fault lives in the files of the call alone.
func TestTheTreeIsNotTouched(t *testing.T) {
	t.Parallel()
	planted := small(t)
	overlay, good, _, err := planted.plant([]faults.Fault{wrong("a value", nil)}, t.TempDir())
	if err != nil || len(good) != 1 {
		t.Fatalf("it planted %d: %v", len(good), err)
	}
	for _, name := range []string{"a/a.go", "a/planted_fault.go"} {
		if at := overlay[planted.path(name)]; at == "" || strings.HasPrefix(at, planted.root) {
			t.Errorf("%s is taken from %q", name, at)
		}
	}
}

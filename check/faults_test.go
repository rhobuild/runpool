// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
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
		"a/a_test.go": test + "func TestHalf(t *testing.T) {\n\tt.Run(\"of four\", func(t *testing.T) {\n" +
			"\t\tif half, _ := Half(4); half != 2 {\n\t\t\tt.Error(half)\n\t\t}\n\t})\n\tt.Run(\"of zero\", func(t *testing.T) { _, _ = Half(0) })\n" +
			"\tt.Run(\"of zero and two\", func(t *testing.T) {\n\t\tif half, _ := Half(2); half != 1 {\n\t\t\tt.Error(half)\n\t\t}\n\t})\n}\n\n" +
			"func TestClose(t *testing.T) {\n\td := Door{true}\n\td.Close()\n\tif d.Open {\n\t\tt.Error(\"it is open\")\n\t}\n}\n\n" +
			"func TestFails(t *testing.T) { t.Error(Rest(3)) }\n\nfunc TestSkips(t *testing.T) { t.Skip(Rest(3)) }\n",
		"whole/whole_test.go": strings.Replace(test, "\"testing\"", "(\n\t\"testing\"\n\n\t\"example.test/a/a\"\n)", 1) +
			"func TestRest(t *testing.T) {\n\tif a.Rest(3) != 1 {\n\t\tt.Error(\"of three\")\n\t}\n}\n",
		"b/b.go":      "package a\n\nfunc One() int { return 1 }\n",
		"b/b_test.go": test + "func TestOne(t *testing.T) {\n\tif One() != 1 {\n\t\tt.Error(\"it is not\")\n\t}\n}\n",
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

func TestEachWayInWhichAFaultPasses(t *testing.T) {
	t.Parallel()
	list := []faults.Fault{
		wrong("a value", nil),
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
		wrong("a test that fails", func(f *faults.Fault) { f.Test = "TestFails" }),
		wrong("a test that skips", func(f *faults.Fault) { f.Test = "TestSkips" }),
	}
	v := refused(t.Context(), small(t), list, time.Minute)
	if v.err != nil {
		t.Fatal(v.err)
	}
	got := shown(v.problems)
	slices.Sort(got)
	same(t, got,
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
		"a/c.go: the fault “no file”: its file is gone")
	if v.read != 4 { // the three that are refused and the one that is not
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
	}
	v := refused(t.Context(), small(t), list, time.Minute)
	if v.err != nil {
		t.Fatal(v.err)
	}
	same(t, shown(v.problems), "a/a.go:6: the fault “no name”: it does not compile: undefined: m")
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
	v := refused(t.Context(), small(t), []faults.Fault{hangs}, time.Second)
	same(t, shown(v.problems),
		"a/a.go:6: the fault “for ever”: TestHalf/of_four does not end with it, and a test has to fail by itself")
}

// TestWhatNeedsAnEngineIsSaid, since no fault of that list is judged here.
func TestWhatNeedsAnEngineIsSaid(t *testing.T) {
	list, engine := faults.List, faults.Engine
	t.Cleanup(func() { faults.List, faults.Engine = list, engine })
	faults.List, faults.Engine = nil, []faults.Fault{wrong("a value", nil)}
	same(t, judgeFaults(t.Context(), small(t), asked{}).waits, "1 faults, which need a Docker host")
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

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// ofTheTool are the files whose tests are about the simulator as a tool. Each
// test of any other file shows something that GitHub does.
var ofTheTool = []string{"calls_test.go", "faults_test.go", "marks_test.go", "quiet_test.go", "transport_test.go", "world_test.go"}

func TestEveryBehaviorHasItsMark(t *testing.T) {
	var fields, shown []string
	for _, m := range marks {
		if m.does == "" || len(m.measured) == 0 && m.assumed == "" {
			t.Errorf("the mark %+v says neither measured nor assumed", m)
		}
		fields = append(fields, m.fields...)
		shown = append(shown, m.shown)
	}
	var want []string
	for _, f := range reflect.VisibleFields(reflect.TypeFor[Behavior]()) {
		want = append(want, f.Name)
	}
	same(t, "the fields of Behavior", want, fields)
	same(t, "the tests that show a behaviour", testsOf(t, ".", ofTheTool...), shown)
}

// same reports what one list has and the other does not, and what is twice.
func same(t *testing.T, what string, exist, marked []string) {
	t.Helper()
	slices.Sort(exist)
	slices.Sort(marked)
	if !slices.Equal(exist, marked) {
		t.Errorf("%s are\n%v\nand the marks have\n%v", what, exist, marked)
	}
}

// A mark names what is there: a test of the contract, or a record.
func TestWhatMeasuredABehaviorExists(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	contract := testsOf(t, filepath.Join(root, "test", "contract", "githubactions"))
	for _, m := range marks {
		for _, by := range m.measured {
			if strings.HasPrefix(by, "Test") {
				if !slices.Contains(contract, by) {
					t.Errorf("%q names %s, which is no test of the contract", m.does, by)
				}
			} else if _, err := os.Stat(filepath.Join(root, "docs", "adrs", by)); err != nil {
				t.Errorf("%q names a record: %v", m.does, err)
			}
		}
	}
}

// testsOf are the tests that the files of a folder declare, whatever their
// build tags, but for the files left out.
func testsOf(t *testing.T, folder string, but ...string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(folder, "*_test.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no test in %s: %v", folder, err)
	}
	var names []string
	for _, path := range files {
		if slices.Contains(but, filepath.Base(path)) {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			if f, ok := d.(*ast.FuncDecl); ok && f.Recv == nil && strings.HasPrefix(f.Name.Name, "Test") && f.Name.Name != "TestMain" {
				names = append(names, f.Name.Name)
			}
		}
	}
	return names
}

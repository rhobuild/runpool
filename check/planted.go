// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// fault is code that a rule has to refuse.
type fault struct {
	rule string // the linter that tells it
	what string
	code string // after the clause of the package, or the whole file
}

// planted has one fault for each thing that .golangci.yml asks of the code. A
// file of tests is one too, where some calls are allowed that nothing else may
// make.
var planted = []fault{
	{"bodyclose", "an answer of HTTP that is left open", `import "net/http"

func F(q *http.Request) int {
	a, err := http.DefaultClient.Do(q)
	if err != nil {
		return 0
	}
	return a.StatusCode
}`},
	{"errcheck", "an error that is dropped", `import "os"

func F() { os.Chdir("/") }`},
	{"errcheck", "an error that is given to _", `import "os"

func F() { _ = os.Chdir("/") }`},
	{"errcheck", "what a writer held back and could not write", `import "bufio"

func F(w *bufio.Writer) { w.Flush() }`},
	{"errorlint", "an error that is compared with ==", `import "io"

func F(err error) bool { return err == io.EOF }`},
	{"errorlint", "an error whose type is asserted", `import "io/fs"

func F(err error) bool { _, ok := err.(*fs.PathError); return ok }`},
	{"errorlint", "an error that is wrapped without %w", `import "fmt"

func F(err error) error { return fmt.Errorf("a: %v", err) }`},
	{"exhaustive", "a switch that leaves a value to its default", `type T int

const (
	A T = iota
	B
)

func F(t T) int {
	switch t {
	case A:
		return 1
	default:
		return 2
	}
}`},
	{"forbidigo", "context.Background", `import "context"

func F() context.Context { return context.Background() }`},
	{"forbidigo", "context.TODO", `import "context"

func F() context.Context { return context.TODO() }`},
	{"forbidigo", "context.WithoutCancel", `import "context"

func F(c context.Context) context.Context { return context.WithoutCancel(c) }`},
	{"forbidigo", "os.IsNotExist", `import "os"

func F(err error) bool { return os.IsNotExist(err) }`},
	{"forbidigo", "os.IsExist", `import "os"

func F(err error) bool { return os.IsExist(err) }`},
	{"forbidigo", "os.IsPermission", `import "os"

func F(err error) bool { return os.IsPermission(err) }`},
	{"forbidigo", "os.WriteFile", `import "os"

func F() error { return os.WriteFile("a", nil, 0o600) }`},
	{"forbidigo", "os.WriteFile by another name of its package", `import o "os"

func F() error { return o.WriteFile("a", nil, 0o600) }`},
	{"forbidigo", "time.Sleep", `import "time"

func F() { time.Sleep(1) }`},
	{"forbidigo", "time.Sleep in a test", `package a

import (
	"testing"
	"time"
)

func TestF(*testing.T) { time.Sleep(1) }`},
	{"forbidigo", "json.Unmarshal", `import "encoding/json"

func F(b []byte) (v int, err error) { return v, json.Unmarshal(b, &v) }`},
	{"gofmt", "a file that is not in the form of gofmt", `func  F() {}`},
	{"govet", "a format that is not of its argument", `import "fmt"

func F() string { return fmt.Sprintf("%d", "a") }`},
	{"govet", "a nil that is read", `func F(p *struct{ N int }) int {
	if p == nil {
		return p.N
	}
	return 0
}`},
	{"govet", "a field that is written and never read", `type T struct{ N int }

func F(all []T) {
	for _, t := range all {
		t.N = 1
	}
}`},
	{"noctx", "a program that nothing can stop", `import "os/exec"

func F() error { return exec.Command("a").Run() }`},
	{"nolintlint", "a rule that is taken off with no reason", `import "os"

func F() { os.Chdir("/") } //nolint:errcheck`},
	{"nolintlint", "every rule taken off", `import "os"

func F() { os.Chdir("/") } //nolint // why`},
	{"nolintlint", "a rule that is taken off where nothing breaks it", `func F() {} //nolint:errcheck // why`},
	{"rowserrcheck", "rows whose error is never read", `import (
	"context"
	"database/sql"
)

func F(c context.Context, db *sql.DB) (n int, err error) {
	rows, err := db.QueryContext(c, "")
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		n++
	}
	return n, nil
}`},
	{"sqlclosecheck", "rows that are left open", `import (
	"context"
	"database/sql"
)

func F(c context.Context, db *sql.DB) (n int, err error) {
	rows, err := db.QueryContext(c, "")
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		n++
	}
	return n, rows.Err()
}`},
	{"staticcheck", "a pattern that never compiles", `import "regexp"

var R = regexp.MustCompile("(")`},
	{"staticcheck", "code that has a simpler form", `func F(b bool) bool { return b == true }`},
	{"staticcheck", "a comment that begins with another name", `// G does nothing.
func F() {}`},
	{"unused", "a function that nobody calls", `func f() {}`},
}

// silent is what is wrong when nobody would hear of an exception to delete.
const silent = "the linter does not say which exceptions excuse nothing: warn-unused has to be true"

// unrefused gives the rules that let their fault pass. Each fault is a package
// of a module that stands apart, so the exceptions of the tree do not reach it.
func (t *tree) unrefused(ctx context.Context, program string) ([]problem, error) {
	folder, err := os.MkdirTemp("", "runpool-check-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(folder) }() // what stays is in the temporary folder
	apart := &tree{root: folder}
	err = apart.write("go.mod", "module example.test/planted\n\ngo 1.25\n")
	for i, f := range planted {
		name, code := "a.go", "// Package a has a fault.\npackage a\n\n"+f.code
		if strings.HasPrefix(f.code, "package a\n") {
			name, code = "a_test.go", f.code
		}
		err = errors.Join(err, apart.write(fmt.Sprintf("%d/%s", i, name), code+"\n"))
	}
	if err != nil {
		return nil, err
	}
	said, err := t.golangci(ctx, folder, nil, program, "./...")
	if err != nil {
		return nil, err
	}
	return letPass(said)
}

// letPass gives the faults that no issue tells by its rule. The folders of the
// exceptions are not in that module, so the linter has to say that some excuse
// nothing there.
func letPass(said linted) (passed []problem, err error) {
	told := map[string]bool{}
	for _, i := range said.Issues {
		if i.FromLinter == "typecheck" { // no rule was asked then
			return nil, fmt.Errorf("a planted fault does not compile: %s", i.Text)
		}
		told[path.Dir(filepath.ToSlash(i.Pos.Filename))+" "+i.FromLinter] = true
	}
	for i, f := range planted {
		if !told[fmt.Sprintf("%d %s", i, f.rule)] {
			passed = append(passed, problem{path: rules, what: f.rule + " lets this pass: " + f.what})
		}
	}
	if !slices.ContainsFunc(said.Report.Warnings, func(w struct{ Tag, Text string }) bool { return strings.HasPrefix(w.Text, excusesNothing) }) {
		passed = append(passed, problem{path: rules, what: silent})
	}
	return passed, nil
}

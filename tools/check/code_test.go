// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// What the linter says that it left is not judged, and is told.
func TestARunOfTheLinterThatJudgedNothing(t *testing.T) {
	planted := plant(t, nil)
	for _, test := range []struct{ says, ends, want string }{
		{`{"Issues":[]}`, "0", "[] <nil>"},
		{`{"Issues":[],"Report":{"Warnings":[{"Text":"a rule was left out"}]}}`, "0", "[a rule was left out] <nil>"},
		{"no rules here", "0", "ended with 0: no rules here"},
		{`{"Issues":[]}`, "1", "ended with 1"},
		{`{"Issues":[],"Report":{"Error":"no package"}}`, "0", "no package"},
	} {
		said, err := planted.golangci(t.Context(), planted.root, speaks(test.says, test.ends), os.Args[0])
		_, left := planted.refusals([]linted{said})
		if got := fmt.Sprint(left, " ", err); !strings.Contains(got, test.want) {
			t.Errorf("%s gave %s; want %q", test.says, got, test.want)
		}
	}
}

// The go command names a file from the module where it runs.
func TestWhatDoesNotCompileIsToldAtItsLine(t *testing.T) {
	planted := plant(t, map[string]string{"a.go": "", "b/go.mod": "", "b/a.go": "", "b/c.go": ""})
	said := issue{FromLinter: "typecheck", Text: ": # example.test/b\n./c.go:3:2: undefined: x"}
	said.Pos.Filename, said.Pos.Line = "b/a.go", 1
	found, _ := planted.refusals([]linted{{Issues: []issue{said}}})
	same(t, shown(found), "b/c.go:3: undefined: x")
}

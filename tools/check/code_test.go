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

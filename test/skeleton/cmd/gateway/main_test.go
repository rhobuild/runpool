// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The gateway is what a job may speak to, so what it links is what has to be
// judged with it.
func TestTheGatewayLinksTheStandardLibraryAlone(t *testing.T) {
	list := exec.CommandContext(t.Context(), "go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", ".")
	list.Env = append(os.Environ(), "GOOS=linux", "CGO_ENABLED=0")
	out, err := list.Output()
	if err != nil {
		t.Fatal(err)
	}
	own := 0
	for path := range strings.FieldsSeq(string(out)) {
		if !strings.HasPrefix(path, "github.com/rhobuild/runpool/v2/") {
			t.Errorf("it links %s", path)
		}
		own++
	}
	if own == 0 {
		t.Error("no package was listed")
	}
}

func TestAWrongOrderIsNoRun(t *testing.T) {
	for _, test := range []struct {
		name, input string
		arguments   []string
		code        int
		log         string
	}{
		{"none", "", nil, 2, usage},
		{"one that is not known", "", []string{"more"}, 2, usage},
		{"a gateway with more words", "", []string{"serve", "more"}, 2, usage},
		{"a gateway with no policy", "", []string{"serve"}, 1, "the policy did not come whole: EOF after 0 bytes"},
		{"a call with no list", "", []string{"call"}, 2, "the list of calls: EOF"},
		{"a call with an empty list", "[]\n", []string{"call"}, 0, ""},
	} {
		var log bytes.Buffer
		code := run(t.Context(), test.arguments, strings.NewReader(test.input), io.Discard, &log)
		if code != test.code || (log.Len() > 0) != (code != 0) || !strings.Contains(log.String(), test.log) {
			t.Errorf("%s: it ends with %d and says %q", test.name, code, log.String())
		}
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package translate

import (
	"errors"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/config/document"
)

// TestAFileOfNoOlderVersionGivesNothing, and is refused for its version alone: its fields are those of
// another format. No text of it is told, since one may be a secret in a wrong place.
func TestAFileOfNoOlderVersionGivesNothing(t *testing.T) {
	for name, test := range map[string]struct {
		text string
		line int
	}{
		"a file of version 2":       {"apiVersion: runpool.rhobuild.com/v2\nisolation: none\n", 1},
		"a file of a later version": {"isolation: none\napiVersion: runpool.rhobuild.com/v3\n", 2},
		"a file of nobody":          {"isolation: none\n", 1},
		"a secret for a version":    {"isolation: none\napiVersion: ghp_madeup\n", 2},
	} {
		result, err := Config("config.yaml", []byte(test.text), "amd64")
		problems, is := errors.AsType[document.Problems](err)
		if !is || len(problems) != 1 || problems[0].Field != "apiVersion" || problems[0].Place.Line != test.line || result.File != nil || strings.Contains(err.Error(), "madeup") {
			t.Errorf("%s: it gives %d bytes, and says\n%v", name, len(result.File), err)
		}
	}
}

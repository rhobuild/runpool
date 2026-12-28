// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runner_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/runner"
)

func TestTheImageOfADockerfile(t *testing.T) {
	for name, test := range map[string]struct{ text, want string }{
		"after a comment":   {"# FROM another\nFROM registry.test/runner:1@sha256:0f\nUSER 0\n", "registry.test/runner:1@sha256:0f"},
		"with a stage":      {"from registry.test/runner:1 AS one\nFROM one\n", "registry.test/runner:1"},
		"with none":         {"# FROM another\nUSER 0\n", ""},
		"with half of none": {"FROM\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "Dockerfile")
			if err := os.WriteFile(file, []byte(test.text), 0o600); err != nil {
				t.Fatal(err)
			}
			if got, err := runner.Image(file); got != test.want || (err == nil) != (test.want != "") {
				t.Errorf("it gave %q, %v; want %q", got, err, test.want)
			}
		})
	}
	if got, err := runner.Image(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Errorf("of no file it gave %q", got)
	}
}

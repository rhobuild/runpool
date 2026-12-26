// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"os"
	"strings"
	"testing"
)

func example(t *testing.T, path string) string {
	t.Helper()
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(file)
}

// TestTheExamplesLoad, and a job that copies the example workflow gets the profile
// of whoever copies the smallest file.
func TestTheExamplesLoad(t *testing.T) {
	everything := example(t, "testdata/everything.yaml")
	parsed(t, everything)
	for _, path := range lacks(t, everything) {
		t.Errorf("%s is a field, and the example with everything does not have it", path)
	}
	word := parsed(t, example(t, "testdata/smallest.yaml")).Profiles[0].Name
	if !strings.Contains(example(t, "../../../deploy/workflows/example.yml"), "\n    runs-on: "+word+"\n") {
		t.Errorf("no job of the example workflow asks for %s", word)
	}
}

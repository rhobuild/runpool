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

// TestTheExamplesLoad with nothing to tell, the smallest on either architecture, and a
// job that copies the example workflow gets the profile of whoever copies that one.
func TestTheExamplesLoad(t *testing.T) {
	everything := example(t, "testdata/everything.yaml")
	accepted(t, judged{file: everything})
	for _, path := range lacks(t, everything) {
		t.Errorf("%s is a field, and the example with everything does not have it", path)
	}
	file := example(t, "testdata/smallest.yaml")
	accepted(t, judged{file: file})
	if _, err := Parse("config.yaml", []byte(file), "arm64"); err != nil {
		t.Errorf("on arm64 the smallest is refused:\n%v", err)
	}
	word := parsed(t, file).Profiles[0].Name
	if !strings.Contains(example(t, "../../deploy/workflows/example.yml"), "\n    runs-on: "+word+"\n") {
		t.Errorf("no job of the example workflow asks for %s", word)
	}
}

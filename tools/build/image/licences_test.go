// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package image

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestAPartGivesEachTextOfItsTerms: without them nobody may give it to somebody else.
func TestAPartGivesEachTextOfItsTerms(t *testing.T) {
	from, to := t.TempDir(), filepath.Join(t.TempDir(), "one")
	want := []string{"COPYING.LESSER", "COPYRIGHT-MUSL", "LICENSE-3RD-PARTY.md", "License.txt", "NOTICE", "PATENTS"}
	for _, name := range append([]string{"README.md", "licence.go"}, want...) {
		if err := os.WriteFile(filepath.Join(from, name), []byte(name), 0o400); err != nil {
			t.Fatal(err)
		}
	}
	if err := (part{"one", from}).copy(to); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(to)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, file := range files {
		got = append(got, file.Name())
	}
	if !slices.Equal(got, want) {
		t.Errorf("it gave %q; want %q", got, want)
	}
	if err := (part{"empty", t.TempDir()}).copy(filepath.Join(t.TempDir(), "one")); err == nil {
		t.Error("a part with no text is taken")
	}
}

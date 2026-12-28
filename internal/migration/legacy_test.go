// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package migration

import (
	"errors"
	"slices"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/legacy/app"
	"github.com/rhobuild/runpool/v2/internal/legacy/config"
	"github.com/rhobuild/runpool/v2/internal/legacy/store"
)

// TestWhatVersionOneUsesIsRefused asks the programs of 1.x themselves, which are
// still in this tree, so that the names by which version 2 refuses its store, its
// configuration and its variables are theirs. It leaves with them.
func TestWhatVersionOneUsesIsRefused(t *testing.T) {
	dir := t.TempDir()
	s, err := store.Open(dir, store.DefaultRetryBudget)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	left := map[string]error{
		"its volume":        Volume(dir),
		"its configuration": Left(config.APIVersion, t.TempDir(), nil),
	}

	// It asks for most of its variables only when a file is named, for a few only when none
	// is, and for the image of its capsules elsewhere.
	var asked []string
	with := func(set, value string) func(name string) string {
		return func(name string) string {
			asked = append(asked, name)
			if name == set {
				return value
			}
			return ""
		}
	}
	_, byFile := config.Load(with(config.EnvConfigFile, t.TempDir()))
	_, byItself := config.Load(with(config.EnvGitHubURL, "https://github.com/acme/app"))
	_, image := app.CapsuleImage(with("", ""), "")
	if byFile == nil || byItself == nil || image != nil {
		t.Errorf("1.x takes a folder for a file: %v; or goes on with no token: %v; or has no image: %v", byFile, byItself, image)
	}
	slices.Sort(asked)
	asked = slices.Compact(asked)
	if len(asked) != 16 { // the folder of its state is read by its command alone
		t.Errorf("1.x asks for %q", asked)
	}
	for _, name := range asked {
		left[name] = Left("", t.TempDir(), []string{name + "=any"})
	}
	for name, err := range left {
		if r := (*Refusal)(nil); !errors.As(err, &r) {
			t.Errorf("%s is not refused: %v", name, err)
		}
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package image

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/tools/build/iptables"
)

// TestNothingOfTheMachineStaysInAFile: neither the rights that it gives to a new file
// nor the hour at which one was made enter the image.
func TestNothingOfTheMachineStaysInAFile(t *testing.T) {
	root := t.TempDir()
	folder := Folder(root, "arm64")
	program, err := os.Executable() // a program that links modules
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	tools := filepath.Join(folder, "runpool-tools")
	link := filepath.Join(tools, "iptables")
	if err := errors.Join(
		os.MkdirAll(filepath.Join(tools, "licences"), 0o700),
		os.WriteFile(filepath.Join(tools, iptables.Program), []byte("runs"), 0o700),
		os.WriteFile(filepath.Join(tools, "licences", "musl"), []byte("text"), 0o755),
		os.Symlink(iptables.Program, link),
		os.WriteFile(filepath.Join(root, "LICENSE"), []byte("ours"), 0o600),
		os.WriteFile(filepath.Join(root, "NOTICE"), []byte("ours too"), 0o600),
		os.WriteFile(filepath.Join(folder, "runpool"), content, 0o700),
		os.WriteFile(filepath.Join(folder, "runpool-helper"), content, 0o700),
	); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := errors.Join(os.Chtimes(filepath.Join(tools, iptables.Program), old, old), os.Chtimes(filepath.Join(tools, "licences"), old, old)); err != nil {
		t.Fatal(err)
	}
	made, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // a second call finds what the first one left
		if err := Gather(t.Context(), GoCommand(), root, "arm64"); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]fs.FileMode{
		"runpool": 0o755, "runpool-tools/" + iptables.Program: 0o755, "runpool-tools/licences": fs.ModeDir | 0o755,
		"runpool-tools/licences/musl": 0o644, "licences/runpool/LICENSE": 0o644, "licences/runpool/NOTICE": 0o644, "licences/go/LICENSE": 0o644,
	} {
		got, err := os.Lstat(filepath.Join(folder, filepath.FromSlash(name)))
		if err != nil {
			t.Error(err)
		} else if got.Mode() != want || !got.ModTime().After(old.Add(time.Minute)) {
			t.Errorf("%s has %v of %v; want %v of now", name, got.Mode(), got.ModTime(), want)
		}
	}
	if got, err := os.Lstat(link); err != nil || !got.ModTime().After(made.ModTime()) {
		t.Errorf("the link is still the one of before: %v, %v", got, err)
	}
	if to, err := os.Readlink(link); err != nil || to != iptables.Program {
		t.Errorf("the link names %q, %v", to, err)
	}
	// The licences are of the modules that the program links, and of no other of go.mod.
	linked, err := filepath.Glob(filepath.Join(folder, "licences", "github.com", "opencontainers", "go-digest@*", "LICENSE"))
	other, wrong := filepath.Glob(filepath.Join(folder, "licences", "modernc.org", "*"))
	if err := errors.Join(err, wrong); err != nil || len(linked) != 1 || len(other) > 0 {
		t.Errorf("a module that the program links has the licence %v, and those that it does not link have %v: %v", linked, other, err)
	}
}

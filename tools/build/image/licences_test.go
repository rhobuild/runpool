// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package image

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAPartGivesEachTextOfItsTerms(t *testing.T) {
	from, to := t.TempDir(), filepath.Join(t.TempDir(), "one")
	all := []string{"LICENSE", "LICENSE-3RD-PARTY.md", "License.txt", "COPYING.LESSER", "COPYRIGHT-MUSL", "NOTICE", "PATENTS"}
	for _, name := range append([]string{"README.md", "licence.go", "main.go"}, all...) {
		if err := os.WriteFile(filepath.Join(from, name), []byte(name), 0o400); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(from, "licenses"), 0o755); err != nil {
		t.Fatal(err)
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
	slices.Sort(all)
	if !slices.Equal(got, all) {
		t.Errorf("it gave %q; want %q", got, all)
	}
}

// TestAPartWithNoTextIsRefused: without one nobody may give it to somebody else.
func TestAPartWithNoTextIsRefused(t *testing.T) {
	for _, one := range []part{{"empty", t.TempDir()}, {"nowhere", ""}, {"gone", filepath.Join(t.TempDir(), "gone")}} {
		if err := one.copy(filepath.Join(t.TempDir(), "one")); err == nil {
			t.Errorf("%s is taken", one.name)
		}
	}
}

// TestTheLicencesAreOfWhatAProgramLinks asks this very test, which is a program that
// links modules, and Go, which knows where they are.
func TestTheLicencesAreOfWhatAProgramLinks(t *testing.T) {
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(t.TempDir(), "licences")
	if err := Licences(t.Context(), GoCommand(), []string{program, program}, to); err != nil {
		t.Fatal(err)
	}
	module, err := filepath.Glob(filepath.Join(to, "github.com", "opencontainers", "go-digest@*", "LICENSE"))
	_, lost := os.Stat(filepath.Join(to, "go", "LICENSE"))
	if err := errors.Join(err, lost); err != nil || len(module) != 1 {
		t.Errorf("Go or a module has none: %v, %v", module, err)
	}
	if other, err := filepath.Glob(filepath.Join(to, "modernc.org", "*")); other != nil || err != nil {
		t.Errorf("it has %v, which this program does not link: %v", other, err)
	}
}

// TestGoIsAskedWithTheSettingsOfTheBuild: a newer Go of this computer would give its own
// licence for the one that compiled the programs.
func TestGoIsAskedWithTheSettingsOfTheBuild(t *testing.T) {
	t.Setenv("GOFLAGS", "-tags=here")
	said, err := GoCommand("GOFLAGS=-mod=readonly")(t.Context(), "env", "GOFLAGS")
	if got := strings.TrimSpace(string(said)); err != nil || got != "-mod=readonly" {
		t.Errorf("it said %q, %v", got, err)
	}
}

// TestAModuleThatGoDoesNotKnowIsMissed: a program with the licence of all but one of its
// parts may be given to nobody.
func TestAModuleThatGoDoesNotKnowIsMissed(t *testing.T) {
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	but := func(ctx context.Context, arguments ...string) ([]byte, error) {
		if arguments[0] == "mod" {
			arguments = arguments[:len(arguments)-1]
		}
		return GoCommand()(ctx, arguments...)
	}
	err = Licences(t.Context(), but, []string{program}, filepath.Join(t.TempDir(), "licences"))
	if err == nil || !strings.Contains(err.Error(), "modules") {
		t.Errorf("it said %v", err)
	}
}

func TestAReplacedModuleIsRefused(t *testing.T) {
	folder := t.TempDir()
	for name, text := range map[string]string{
		"go.mod":    "module example.test/a\n\ngo 1.25\n\nrequire example.test/b v1.0.0\n\nreplace example.test/b => ./b\n",
		"main.go":   "package main\n\nimport \"example.test/b\"\n\nfunc main() { b.B() }\n",
		"b/go.mod":  "module example.test/b\n\ngo 1.25\n",
		"b/b.go":    "package b\n\nfunc B() {}\n",
		"b/LICENSE": "text",
	} {
		name = filepath.Join(folder, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(name), 0o755), os.WriteFile(name, []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	program := filepath.Join(folder, "program")
	build := exec.Command("go", "build", "-o", program, ".")
	build.Dir, build.Env = folder, append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off")
	if said, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, said)
	}
	err := Licences(t.Context(), GoCommand(), []string{program}, filepath.Join(folder, "licences"))
	if err == nil || !strings.Contains(err.Error(), "example.test/b is replaced") {
		t.Errorf("it said %v", err)
	}
}

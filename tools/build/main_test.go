// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
)

const (
	capsule = "example.com/capsule@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	tag     = "v2.0.0-rc.1"
)

// TestMain lets this program stand for the command.
func TestMain(m *testing.M) {
	if os.Getenv("BUILD_TEST_CALL") == "1" {
		main()
		os.Exit(0) // a main that comes back may not run the tests, which start this program again
	}
	os.Exit(m.Run())
}

// TestAProgramStatesTheTagThatItWasBuiltFrom builds this tree under a tag of its own, in
// a clone with no more history than the one that GitHub's runner makes, and asks the
// program what it is.
func TestAProgramStatesTheTagThatItWasBuiltFrom(t *testing.T) {
	if testing.Short() {
		t.Skip("it compiles the programs twice")
	}
	type version struct {
		Version, Commit string
		Dirty           bool
		CapsuleImage    string `json:"capsule_image"`
	}
	root, here := cloneAt(t), runtime.GOOS+"/"+runtime.GOARCH
	program := filepath.Join(root, "dist", runtime.GOOS, runtime.GOARCH, "runpool")
	says := func() (says version) {
		if err := build(t.Context(), root, here, capsule); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(program, "version", "--json").Output()
		if err := errors.Join(err, json.Unmarshal(out, &says)); err != nil {
			t.Fatalf("%v in %s", err, out)
		}
		return says
	}
	if got, want := says(), (version{tag, git(t, root, "rev-parse", "HEAD"), false, capsule}); got != want {
		t.Errorf("the program is %+v; want %+v", got, want)
	}

	// A file that git does not know is enough: it may be a source that the program was
	// compiled with.
	if err := os.WriteFile(filepath.Join(root, "stray.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := says(); !got.Dirty {
		t.Errorf("a program of a changed tree does not say so: %+v", got)
	}
	if out, err := exec.Command(program, "version", "--check-release="+tag).CombinedOutput(); err == nil {
		t.Errorf("a program of a changed tree passes for the release: %s", out)
	}

	// Left to itself, Go leaves the history out where git is missing.
	goroot, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(strings.TrimSpace(string(goroot)), "bin"))
	if err := build(t.Context(), root, here, capsule); err == nil {
		t.Error("a program is built with no version where git is missing")
	}
}

// TestTheSettingsOfAPersonEnterNoProgram: what he compiles is what anybody else does.
func TestTheSettingsOfAPersonEnterNoProgram(t *testing.T) {
	if testing.Short() {
		t.Skip("it compiles the programs")
	}
	root := cloneAt(t)
	t.Setenv("GOWORK", filepath.Join(t.TempDir(), "go.work")) // which is not there
	t.Setenv("GOAMD64", "v3")
	t.Setenv("GOFLAGS", "-tags=netgo")
	t.Setenv("GOFIPS140", "latest")
	t.Setenv("GOEXPERIMENT", "nojsonv2")
	if err := build(t.Context(), root, "linux/amd64", ""); err != nil {
		t.Fatal(err)
	}
	info, err := buildinfo.ReadFile(filepath.Join(root, "dist", "linux", "amd64", "runpool-helper"))
	if err != nil {
		t.Fatal(err)
	}
	for _, setting := range info.Settings {
		if slices.Contains([]string{"-tags", "GOFIPS140", "GOEXPERIMENT"}, setting.Key) || setting.Key == "GOAMD64" && setting.Value != "v1" {
			t.Errorf("the program has %s=%s", setting.Key, setting.Value)
		}
	}
	// His computer may have a newer Go too, and go takes the newest that it finds.
	module := t.TempDir()
	if err := os.WriteFile(filepath.Join(module, "go.mod"), []byte("module one\n\ngo 1.25.3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := exact(t.Context(), module); err != nil || !slices.Contains(got, "GOTOOLCHAIN=go1.25.3") {
		t.Errorf("the module of Go 1.25.3 is compiled with %q, %v", got, err)
	}
}

// TestACallThatIsStoppedEndsByItself: a verb takes away what it made, such as a container
// with every right, only when the signal does not end the program. A terminal that closes
// sends SIGHUP.
func TestACallThatIsStoppedEndsByItself(t *testing.T) {
	bin := t.TempDir() // it has a go that does not end
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\necho up >&2\nexec /bin/sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, signal := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		command := exec.CommandContext(t.Context(), os.Args[0])
		command.Args = command.Args[:1]
		command.Env = append(os.Environ(), "BUILD_TEST_CALL=1", "PATH="+bin)
		stderr, err := command.StderrPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := command.Start(); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(stderr, make([]byte, len("up\n"))); err != nil {
			t.Errorf("it asked nothing of Go: %v", err)
		}
		if err := command.Process.Signal(signal); err != nil {
			t.Error(err)
		}
		said, read := io.ReadAll(stderr)
		if err := command.Wait(); err == nil || command.ProcessState.ExitCode() != 1 {
			t.Errorf("after %s it ended with %v, and not by itself, and said %s, %v", signal, command.ProcessState, said, read)
		}
	}
}

// cloneAt commits the files of this tree, as they are now, under the tag, and gives a
// clone that holds that commit and nothing before it.
func cloneAt(t *testing.T) string {
	t.Helper()
	origin := t.TempDir()
	for name := range strings.SplitSeq(git(t, "../..", "ls-files", "-coz", "--exclude-standard"), "\x00") {
		content, err := os.ReadFile(filepath.Join("../..", name))
		if name == "" || errors.Is(err, os.ErrNotExist) {
			continue // deleted here and not yet committed
		}
		to := filepath.Join(origin, name)
		if err := errors.Join(err, os.MkdirAll(filepath.Dir(to), 0o700), os.WriteFile(to, content, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	git(t, origin, "init", "--quiet")
	git(t, origin, "add", "--all")
	git(t, origin, "commit", "--quiet", "--message", "a release")
	git(t, origin, "tag", tag)
	root := filepath.Join(t.TempDir(), "clone")
	git(t, origin, "clone", "--quiet", "--depth", "1", "--branch", tag, "file://"+origin, root)
	return root
}

// git runs git with none of the settings of whoever runs the test.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir, command.Stderr = dir, t.Output()
	command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")
	out, err := command.Output()
	if err != nil {
		t.Fatalf("git %s: %v", args[0], err)
	}
	return strings.TrimSpace(string(out))
}

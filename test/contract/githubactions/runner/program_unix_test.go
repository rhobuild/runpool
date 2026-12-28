// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package runner_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
)

// listener is the name of GitHub's program.
const listener = "Runner.Listener"

// heard is what a program finds around it.
type heard struct {
	Arguments, Environment []string
	Folder                 string
}

// TestMain is the runner itself when it is started by its name. It writes where GitHub's
// writes the reason of its end.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) != listener {
		os.Exit(m.Run())
	}
	folder, err := os.Getwd()
	if err != nil {
		os.Exit(1)
	}
	if err := json.NewEncoder(os.Stderr).Encode(heard{os.Args[1:], os.Environ(), folder}); err != nil {
		os.Exit(1)
	}
	os.Exit(5)
}

// This runs what the container does, in the shell of this computer and by the user that it
// has. The runner has its credential in its own environment, since the arguments of a
// process are for everybody. What it writes on either output comes by the one that an
// engine gives.
func TestTheRunnerFindsItsCredentialInItsEnvironment(t *testing.T) {
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(folder, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(self, filepath.Join(folder, "bin", listener)); err != nil {
		t.Fatal(err)
	}
	var program []string
	bubble(t, nil, func(s *stand) {
		s.image = s.publish("runner", folder, func(_ context.Context, p enginetest.Process) int { takes(p); return 0 })
		s.starts("one")
		program = s.Made()[0].Program
	})
	user, own := slices.Index(program, "/usr/bin/setpriv"), slices.Index(program, "/usr/bin/env")
	if user < 0 || own < user {
		t.Fatalf("it is started by %q", program)
	}
	program = slices.Delete(program, user, own)
	for name, test := range map[string]struct {
		in    string
		code  int
		heard bool
	}{
		"with its credential": {in: credential + ` with \ a mark` + "\nand another line\n", code: 5, heard: true},
		"with its spaces":     {in: "  " + credential + "  \n", code: 5, heard: true},
		"with half of it":     {in: credential, code: 1}, // the input ended before the line did
	} {
		t.Run(name, func(t *testing.T) {
			command := exec.CommandContext(t.Context(), program[0], program[1:]...)
			command.Stdin, command.Env = strings.NewReader(test.in), []string{"HOME=" + folder}
			said, err := command.Output()
			if command.ProcessState == nil || command.ProcessState.ExitCode() != test.code {
				t.Fatalf("it ended with %v and said %s", err, said)
			}
			if !test.heard {
				return
			}
			var got heard
			if err := json.Unmarshal(said, &got); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got.Arguments, []string{"run"}) || got.Folder != folder {
				t.Errorf("it was started with %q in %s", got.Arguments, got.Folder)
			}
			given, _, _ := strings.Cut(test.in, "\n")
			for _, one := range []string{
				"ACTIONS_RUNNER_INPUT_JITCONFIG=" + given, "HOME=" + folder, "ImageOS=of a test", "ACTIONS_RUNNER_PRINT_LOG_TO_STDOUT=",
			} {
				if !slices.Contains(got.Environment, one) {
					t.Errorf("%q is not in its environment, which is %q", one, got.Environment)
				}
			}
		})
	}
}

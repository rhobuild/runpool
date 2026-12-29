// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestMain stands for the program when a test starts it by its name.
func TestMain(m *testing.M) {
	if os.Args[0] == "runpool" {
		main()
		os.Exit(0) // No test may start from here.
	}
	os.Exit(m.Run())
}

// TestAVariableOf1xIsRefused by the program as it is started, which needs its words, its environment and the
// code that comes back. A health check goes by that code too.
func TestAVariableOf1xIsRefused(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), self)
	command.Args = []string{"runpool", "doctor", "--config-only", "--config", "../../deploy/compose/config.yaml"}
	command.Env = []string{"RUNPOOL_TIER=standard"}
	said, err := command.Output()
	exit, _ := errors.AsType[*exec.ExitError](err)
	if exit == nil || exit.ExitCode() != 1 || !strings.Contains(string(said), "RUNPOOL_TIER") {
		t.Errorf("it ends with %v and says %q", err, said)
	}
}

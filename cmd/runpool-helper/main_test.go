// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestMain stands for the program when a test starts it by its name.
func TestMain(m *testing.M) {
	if os.Args[0] == "runpool-helper" {
		fmt.Fprintln(os.Stderr, os.Getpid(), len(os.Environ()))
		main()
		os.Exit(1) // It has ended already, and no test may start from here.
	}
	os.Exit(m.Run())
}

// TestTheHelperStartsAgainInItsOwnProcess, with no variable of its image: it is PID 1 of a
// container, and what it says has to go where it went.
func TestTheHelperStartsAgainInItsOwnProcess(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), self)
	command.Args, command.Env = []string{"runpool-helper", "none"}, []string{"GORACE=atexit_sleep_ms=0"}
	var words, log strings.Builder
	command.Stdout, command.Stderr = &words, &log
	err = command.Run()
	pid := command.Process.Pid
	if want := fmt.Sprintf("%d 1\n%d 0\nrunpool-helper: "+usage+"\n", pid, pid); log.String() != want {
		t.Errorf("it began and logged %q, and not %q", &log, want)
	}
	if words.String() != `{"word":"failed","why":"`+usage+`"}`+"\n" {
		t.Errorf("it says %q", &words)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 79 {
		t.Errorf("it ends with %v", err)
	}
}

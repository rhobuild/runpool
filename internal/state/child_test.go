// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

// children is what the program of the tests does as a process of its own, on
// the store of a folder: a test kills it, or lets it write beside others.
var children = map[string]func(ctx context.Context, dir string, args []string) error{
	"move":  cutInItsMove,
	"write": writer,
}

const (
	// childRole names what this process is, and is empty in the tests.
	childRole = "STATE_TEST_CHILD"
	// oneTest is a process that runs one test and nothing else.
	oneTest = "test"
)

func TestMain(m *testing.M) {
	role := os.Getenv(childRole)
	if role == "" || role == oneTest {
		os.Exit(m.Run())
	}
	do, known := children[role]
	if !known {
		fmt.Fprintln(os.Stderr, "there is no child", role)
		os.Exit(1)
	}
	if err := do(context.Background(), os.Args[1], os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// child gives a process that has not started yet, and that ends with its test.
func child(t *testing.T, role string, args ...string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := exec.CommandContext(t.Context(), self, args...)
	// The race detector lets a process that ends wait for a second more.
	c.Env = append(os.Environ(), childRole+"="+role, "GORACE="+os.Getenv("GORACE")+" atexit_sleep_ms=0")
	return c
}

// inOneProcess runs a test again in another process, for what is of a whole one,
// and says whether this is that other one.
func inOneProcess(t *testing.T) bool {
	t.Helper()
	if os.Getenv(childRole) == oneTest {
		return true
	}
	said, err := child(t, oneTest, "-test.run=^"+strings.ReplaceAll(t.Name(), "/", "$/^")+"$").CombinedOutput()
	if err != nil {
		t.Errorf("%v\n%s", err, said)
	}
	return false
}

// killed says whether a process ended as one that had no time to say goodbye.
func killed(err error) bool {
	var ended *exec.ExitError
	return errors.As(err, &ended) && ended.Sys().(syscall.WaitStatus).Signal() == syscall.SIGKILL
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// acts are the programs that these tests start, each by the name that the binary
// of the tests was started by. The variable ACT, which is one of the order, says
// what the program does, or the one with its own name where one order has several.
var acts = map[string]func(act string) int{"dockerd": dockerd, "run.sh": runOnce}

func TestMain(m *testing.M) {
	name := filepath.Base(os.Args[0])
	if program, ok := acts[name]; ok {
		os.Exit(program(cmp.Or(os.Getenv("ACT"), os.Getenv(name))))
	}
	syscall.Umask(0o022) // What these tests make is as open as they say, whoever runs them.
	os.Exit(m.Run())
}

// stage gives a folder with a program that acts.
func stage(t *testing.T, name string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	if err := os.Symlink(self, filepath.Join(folder, name)); err != nil {
		t.Fatal(err)
	}
	return folder
}

// What Docker 29 writes: a line of its log, and what it says after its log of a
// field that it does not know.
const (
	logged  = `time="2026-12-26T04:00:24.722137718Z" level=info msg="Starting up"`
	refusal = "unable to configure the Docker daemon with file /etc/docker/daemon.json: " +
		"the following directives don't match any configuration option: nonsense"
)

func dockerd(act string) int {
	switch act {
	case "refuse":
		fmt.Fprintf(os.Stderr, "%s\n%s\n", logged, refusal)
	case "serve":
		serve()
	}
	return 1
}

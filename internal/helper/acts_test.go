// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// acts are the programs that these tests start, each by the name that the binary
// of the tests was started by. The variable ACT, which is one of the order, says
// what the program does, or the one with its own name where one order has several.
var acts = map[string]func(act string) int{"dockerd": dockerd, "Runner.Listener": listener, "run.sh": runOnce}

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
	case "tell":
		fmt.Printf("%q %q\n", os.Args[1:], os.Environ())
		return 0
	case "finish":
		return 0
	case "refuse":
		fmt.Fprintf(os.Stderr, "%s\n%s\n", logged, refusal)
	case "leave", "leave with 0":
		child := exec.Command(os.Args[0])
		child.Env, child.Stderr = []string{"ACT=hold"}, os.Stderr
		if err := child.Start(); err != nil {
			panic(err)
		}
		if act == "leave with 0" {
			return 0
		}
	case "hold":
		write("")
	case "stay":
		write(logged)
	case "serve":
		serve()
	}
	return 1
}

// write says a line again and again. A pipe that nobody reads any more ends the
// program, and so do two minutes, which is longer than any test waits.
func write(line string) {
	again := time.NewTicker(10 * time.Millisecond)
	defer again.Stop()
	for range 12000 {
		fmt.Fprintln(os.Stderr, line)
		<-again.C
	}
}

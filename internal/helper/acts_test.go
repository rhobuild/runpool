// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// acts are the programs that these tests start, each by the name that the binary
// of the tests was started by. The variable ACT, which is one of the order, says
// what the program does.
var acts = map[string]func(act string) int{"dockerd": dockerd}

func TestMain(m *testing.M) {
	if program, ok := acts[filepath.Base(os.Args[0])]; ok {
		os.Exit(program(os.Getenv("ACT")))
	}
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
	case "refuse when told":
		told := make(chan os.Signal, 1)
		signal.Notify(told, syscall.SIGTERM)
		fmt.Fprintln(os.Stderr, logged)
		select {
		case <-told:
			fmt.Fprintln(os.Stderr, refusal)
		case <-time.After(10 * time.Second):
		}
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
		write("it starts")
	}
	return 1
}

// write says a line again and again. A pipe that nobody reads any more ends the
// program, and so do ten seconds: none outlives a test that failed.
func write(line string) {
	again := time.NewTicker(10 * time.Millisecond)
	defer again.Stop()
	for range 1000 {
		fmt.Fprintln(os.Stderr, line)
		<-again.C
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

// refusal is what Docker 29 says of a field that it does not know.
const refusal = "unable to configure the Docker daemon with file /etc/docker/daemon.json: " +
	"the following directives don't match any configuration option: nonsense"

func dockerd(act string) int {
	switch act {
	case "tell":
		fmt.Printf("%q %q\n", os.Args[1:], os.Environ())
		return 0
	case "finish":
		return 0
	case "refuse":
		fmt.Fprintf(os.Stderr, "a line\nof its log\n%s\n", refusal)
	case "leave":
		child := exec.Command(os.Args[0])
		child.Env, child.Stderr = []string{"ACT=hold"}, os.Stderr
		if err := child.Start(); err != nil {
			panic(err)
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

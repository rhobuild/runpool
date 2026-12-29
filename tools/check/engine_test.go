// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"errors"
	"maps"
	"net"
	"os/exec"
	"path/filepath"
	"testing"
)

// engined plants a tree of some files on a computer with an engine. One with the text of
// a dash is not there.
func engined(t *testing.T, but map[string]string) *tree {
	t.Helper()
	files := map[string]string{"go.mod": goMod, host + "platform": "linux/arm64"}
	maps.Copy(files, but)
	maps.DeleteFunc(files, func(_, text string) bool { return text == "-" })
	planted := plant(t, files)
	command, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	for _, name := range []string{"go", "git", "docker"} {
		if err := standAs(filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(realGo, command)
	t.Setenv("PATH", bin)
	t.Setenv("GORACE", "atexit_sleep_ms=0") // with the race detector a program waits a second to end
	t.Setenv("DOCKER_DEFAULT_PLATFORM", "linux/s390x")
	return planted
}

// containers gives those that are there.
func containers(t *testing.T, planted *tree) []string {
	t.Helper()
	found, err := filepath.Glob(planted.path(host + "containers/*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// The end of docker run, which a call that is cut kills, is not the end of its container.
func TestACutCallLeavesNoContainer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	planted := engined(t, map[string]string{host + "bases/one": "", host + "hangs": listener.Addr().String()})
	ctx, cut := context.WithCancelCause(t.Context())
	defer cut(nil)
	ended := make(chan error, 1)
	go func() {
		defer listener.Close() // nothing hangs any more
		_, err := planted.inside(ctx, "one")
		ended <- err
	}()
	hangs, err := listener.Accept()
	if err != nil {
		t.Fatalf("no container began: %v", <-ended)
	}
	defer hangs.Close()
	if got := containers(t, planted); len(got) != 1 {
		t.Errorf("before the cut there are %v", got)
	}
	cut(errors.New("somebody ended it"))
	if err := <-ended; err == nil || err.Error() != "somebody ended it while docker ran" {
		t.Errorf("it ended with %v", err)
	}
	if left := containers(t, planted); left != nil {
		t.Errorf("it left %v", left)
	}
}

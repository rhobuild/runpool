// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package main

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A terminal that closes sends SIGHUP to this command, and to nothing that it
// started. The test that hangs holds a connection, which its end alone closes. What it
// prints is more than a pipe holds, so go test has read by then that it began.
func TestNothingOutlivesACallThatIsEnded(t *testing.T) {
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	planted := plant(t, map[string]string{"go.mod": goMod,
		"a_test.go": "package a\n\nimport (\n\t\"io\"\n\t\"net\"\n\t\"os\"\n\t\"strings\"\n\t\"testing\"\n)\n\nfunc TestHangs(t *testing.T) {\n" +
			"\t_, _ = os.Stdout.WriteString(strings.Repeat(\"x\", 1<<20))\n" +
			"\tcall, err := net.Dial(\"tcp\", \"" + listener.Addr().String() + "\")\n\tif err == nil {\n\t\t_, err = io.ReadAll(call)\n\t}\n\tt.Fatal(err)\n}\n"})
	checkout(t, planted)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var out strings.Builder
	command := exec.CommandContext(ctx, os.Args[0])
	command.Stdout, command.Env = &out, append(os.Environ(), "CHECK_TEST_CALL=test ./...")
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	if err := listener.SetDeadline(time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	hangs, err := listener.Accept()
	if err != nil {
		t.Fatalf("no test began: %v", err)
	}
	defer hangs.Close()
	if err := command.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	exit, failed := errors.AsType[*exec.ExitError](command.Wait())
	if !failed || code(exit.ExitCode()) != stopped || !strings.Contains(out.String(), "had not ended: example.test/a TestHangs") {
		t.Errorf("ended with %s and said\n%s", command.ProcessState, out.String())
	}
	if err := hangs.SetReadDeadline(time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := hangs.Read(make([]byte, 1)); errors.Is(err, os.ErrDeadlineExceeded) {
		t.Error("the test goes on after the call")
	}
}

// What makes a container with every right is asked to end first, so that it puts it away.
// One that does not is killed, and what it started too.
func TestPatienceHasAnEnd(t *testing.T) {
	t.Parallel()
	ended := func(patience time.Duration, script string) (said, ready string) {
		planted := plant(t, nil)
		planted.patience = patience
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		go func() {
			comes(func() bool { _, err := os.Stat(planted.path("ready")); return err == nil })
			stop()
		}()
		o, err := planted.start(ctx, planted.root, nil, "sh", "-c", script)
		text, read := os.ReadFile(planted.path("ready"))
		if !errors.Is(err, context.Canceled) || read != nil {
			t.Fatalf("it ended with %v, %v", err, read)
		}
		return o.stdout, strings.TrimSpace(string(text))
	}
	// It starts no program, since a shell may drop a signal that comes as one of its programs ends.
	if said, _ := ended(time.Minute, `trap "echo put away; exit" INT; : >ready; while :; do :; done`); said != "put away\n" {
		t.Errorf("one that ends when it is asked said %q", said)
	}
	_, started := ended(time.Second, `trap "" INT; sleep 600 & echo $! >part; mv part ready; wait`)
	child, err := strconv.Atoi(started)
	if err != nil {
		t.Fatal(err)
	}
	if !comes(func() bool { return errors.Is(syscall.Kill(child, 0), syscall.ESRCH) }) {
		t.Errorf("what it started goes on, and was ended by hand: %v", syscall.Kill(child, syscall.SIGKILL))
	}
}

// comes looks until something is so, for a minute at most.
func comes(so func() bool) bool {
	look := time.NewTicker(10 * time.Millisecond)
	defer look.Stop()
	for end := time.After(time.Minute); !so(); {
		select {
		case <-look.C:
		case <-end:
			return false
		}
	}
	return true
}

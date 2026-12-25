// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

//go:build unix

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// What a program leaves behind may hold its output, and never the call.
func TestAnOutputThatIsHeldEndsToo(t *testing.T) {
	t.Parallel()
	began := time.Now()
	_, err := plant(t, nil).start(t.Context(), ".", nil, "sh", "-c", "sleep 30 &")
	if took := time.Since(began); !errors.Is(err, exec.ErrWaitDelay) || took > 20*time.Second {
		t.Errorf("it took %s: %v", took, err)
	}
}

// A terminal that closes sends SIGHUP to this command, and to nothing that it
// started.
func TestNothingOutlivesACallThatIsEnded(t *testing.T) {
	t.Parallel()
	for _, signal := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(signal.String(), func(t *testing.T) {
			t.Parallel()
			planted := plant(t, map[string]string{
				"go.mod": "module example.test/a\n\ngo 1.25\n",
				"a_test.go": "package a\n\nimport (\n\t\"os\"\n\t\"strconv\"\n\t\"testing\"\n)\n\nfunc TestHangs(t *testing.T) {\n" +
					"\t_ = os.WriteFile(\"now\", []byte(strconv.Itoa(os.Getpid())), 0o600)\n\t_ = os.Rename(\"now\", \"began\")\n\tselect {}\n}\n",
			})
			if out, err := exec.Command("git", "init", "-q", planted.root).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			var out strings.Builder
			command := exec.CommandContext(ctx, os.Args[0])
			command.Dir, command.Stdout = planted.root, &out
			command.Env = append(os.Environ(), "CHECK_TEST_CALL=test")
			if err := command.Start(); err != nil {
				t.Fatal(err)
			}
			var hangs int
			for hangs == 0 && ctx.Err() == nil {
				pid, _ := os.ReadFile(planted.path("began")) // it is not there until the test begins
				hangs, _ = strconv.Atoi(string(pid))
				time.Sleep(10 * time.Millisecond)
			}
			if err := command.Process.Signal(signal); err != nil {
				t.Fatal(err)
			}
			_ = command.Wait() // the code says how it ended
			if got := code(command.ProcessState.ExitCode()); got != stopped {
				t.Errorf("ended with %d and said\n%s", got, out.String())
			}
			for range 500 {
				if errors.Is(syscall.Kill(hangs, 0), syscall.ESRCH) {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			_ = syscall.Kill(hangs, syscall.SIGKILL)
			t.Error("the test goes on after the call")
		})
	}
}

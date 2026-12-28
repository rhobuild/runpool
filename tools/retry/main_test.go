// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
)

// TestMain lets this program stand for the command.
func TestMain(m *testing.M) {
	if os.Getenv("RETRY_TEST_CALL") == "1" {
		main()
		os.Exit(0) // a main that comes back may not run the tests, which start this program again
	}
	os.Exit(m.Run())
}

// A step of a release reads the digest of an image from what the command writes, so nothing
// else goes there.
func TestItEndsWithTheCodeOfTheLastTry(t *testing.T) {
	const ends = `echo run | tee -a "$0"; case $(grep -c run "$0") in 1) exit 7;; 2) exit 8;; *) exit `
	for _, test := range []struct {
		name string
		args []string
		code int
		runs int
	}{
		{"it works at once", []string{"sh", "-c", "echo run"}, 0, 1},
		{"the third try works", []string{"sh", "-c", ends + "0;; esac"}, 0, 3},
		{"no try works", []string{"sh", "-c", ends + "9;; esac"}, 9, 3},
		{"it does not start", []string{"no-such-program"}, 127, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var wrote strings.Builder
				code := run(t.Context(), append(test.args, filepath.Join(t.TempDir(), "runs")), nil, &wrote, io.Discard)
				if code != test.code || wrote.String() != strings.Repeat("run\n", test.runs) {
					t.Errorf("it ended with %d and wrote %q; want %d after %d runs", code, wrote.String(), test.code, test.runs)
				}
			})
		})
	}
	if code := run(t.Context(), nil, nil, io.Discard, io.Discard); code != 2 {
		t.Errorf("with no command it ended with %d", code)
	}
}

// TestASignalReachesTheCommandAndEndsTheTries calls the program itself: a run that is
// cancelled would leave the command behind, or begin it again.
func TestASignalReachesTheCommandAndEndsTheTries(t *testing.T) {
	for _, signal := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		program := exec.Command(os.Args[0], "sh", "-c", "echo up; exec sleep 30")
		program.Env = append(os.Environ(), "RETRY_TEST_CALL=1")
		var said strings.Builder
		program.Stderr = &said
		stdout, err := program.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := program.Start(); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(stdout, make([]byte, len("up\n"))); err != nil {
			t.Error(err)
		}
		if err := program.Process.Signal(signal); err != nil {
			t.Error(err)
		}
		again, err := io.ReadAll(stdout)
		_ = program.Wait() //nolint:errcheck // its code is what is judged
		if code := program.ProcessState.ExitCode(); code != 128+int(signal) || len(again) > 0 || strings.Count(said.String(), "\n") != 1 || err != nil {
			t.Errorf("after %s it ended with %d, wrote %q, %v, and said other than why alone: %s", signal, code, again, err, said.String())
		}
	}
}

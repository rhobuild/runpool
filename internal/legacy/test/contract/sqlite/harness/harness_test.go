// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package harness tries the harness of the durability suite with a stand-in for Docker,
// which starts nothing. It is no part of that suite, which runs where there is no shell.
package harness

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What the suite says for its list, for its whole run and for the test of a round, and
// how many of the writers commit anything.
const (
	lists    = "STANDS_FOR_LIST"
	runs     = "STANDS_FOR_RUN"
	verifies = "STANDS_FOR_ROUND"
	writers  = "STANDS_FOR_WRITERS"
)

func TestMain(m *testing.M) {
	switch filepath.Base(os.Args[0]) {
	case "docker":
		standForDocker(strings.Join(os.Args[1:], " "))
	case "sleep": // nothing here takes time
	default:
		os.Exit(m.Run())
	}
}

// standForDocker says what a suite would, which ends well whatever it ran. A writer that
// commits adds one byte to the log.
func standForDocker(call string) {
	log := filepath.Join(os.Getenv("STANDS_IN"), "kill.log")
	written, err := os.ReadFile(log)
	if err != nil && !errors.Is(err, fs.ErrNotExist) { // there is none before the first writer
		panic(err)
	}
	switch {
	case strings.Contains(call, "-test.list"):
		fmt.Print(os.Getenv(lists))
	case strings.Contains(call, "-test.skip"):
		fmt.Print(os.Getenv(runs))
	case strings.Contains(call, "-test.run"):
		fmt.Print(os.Getenv(verifies))
	case strings.HasPrefix(call, "run -d") && fmt.Sprint(len(written)) != os.Getenv(writers):
		if err := os.WriteFile(log, append(written, '.'), 0o600); err != nil {
			panic(err)
		}
	case strings.HasSuffix(call, "wc -c </state/kill.log"):
		fmt.Println(len(written))
	}
}

// A run of go test ends well too when it ran nothing. The harness reads what passed.
func TestTheDurabilityOfARunThatRanNothingIsNotHeld(t *testing.T) {
	const (
		list     = "TestPragmas\nTestDiskFull\nTestVerifyExisting\n"
		pragmas  = "=== RUN   TestPragmas\n--- PASS: TestPragmas (0.01s)\n"
		full     = "=== RUN   TestDiskFull\n--- PASS: TestDiskFull (0.10s)\n"
		recovers = "=== RUN   TestVerifyExisting\n--- PASS: TestVerifyExisting (0.02s)\nPASS\n"
		nothing  = "testing: warning: no tests to run\nPASS\n"
	)
	for name, test := range map[string]struct{ list, run, round, writers, want string }{
		"all of it ran":                  {list, pragmas + full + "PASS\n", recovers, "3", ""},
		"a test was skipped":             {list, pragmas + "--- SKIP: TestDiskFull (0.00s)\nPASS\n", recovers, "3", "a test was skipped"},
		"a part of one was skipped":      {list, pragmas + full + "    --- SKIP: TestDiskFull/of_a_file (0.00s)\nPASS\n", recovers, "3", "a test was skipped"},
		"a test did not run":             {list, pragmas + "PASS\n", recovers, "3", "TestDiskFull did not run"},
		"no test ran":                    {list, nothing, recovers, "3", "TestPragmas did not run"},
		"the suite has none":             {"TestVerifyExisting\n", nothing, recovers, "3", "the suite has no test"},
		"no round looked at what it did": {list, pragmas + full + "PASS\n", nothing, "3", "TestVerifyExisting did not run"},
		"a round skipped it":             {list, pragmas + full + "PASS\n", "--- SKIP: TestVerifyExisting (0.00s)\nPASS\n", "3", "a test was skipped"},
		"the last writer did nothing":    {list, pragmas + full + "PASS\n", recovers, "2", "round 3: the writer produced no committed work to kill"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, bin := filepath.Join(t.TempDir(), "run1"), t.TempDir()
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			program, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"docker", "sleep"} {
				if err := os.Symlink(program, filepath.Join(bin, name)); err != nil {
					t.Fatal(err)
				}
			}
			c := exec.CommandContext(t.Context(), "bash", "../testdata/remote-harness.sh", dir)
			c.Env = slices.Concat(os.Environ(), []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
				"GORACE=atexit_sleep_ms=0", "STANDS_IN=" + dir, lists + "=" + test.list, runs + "=" + test.run, verifies + "=" + test.round, writers + "=" + test.writers})
			said, err := c.CombinedOutput()
			if held := strings.HasSuffix(string(said), "SQLite durability suite passed\n"); held != (test.want == "") || held != (err == nil) {
				t.Errorf("it ended with %v and said\n%s", err, said)
			}
			if !strings.Contains(string(said), test.want) {
				t.Errorf("it does not say %q:\n%s", test.want, said)
			}
		})
	}
}

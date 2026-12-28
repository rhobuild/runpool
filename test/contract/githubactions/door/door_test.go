// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package door_test

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/door"
	"github.com/rhobuild/runpool/v2/test/summary"
)

// way is the variable that makes of this program a suite that says a name in one of the ways.
const way = "RUNPOOL_TEST_WAY"

// ways are those by which a test can write, whether it means to or not.
var ways = map[string]func(m *testing.M) int{
	"a line":                 func(*testing.M) int { fmt.Println("it is acme"); return 0 },
	"a line with no end":     func(*testing.M) int { fmt.Print("it is ac"); fmt.Print("me"); return 0 },
	"a line in pieces":       func(*testing.M) int { fmt.Println("it is", strings.Repeat("acme ", 1<<15)); return 0 },
	"the standard error":     func(*testing.M) int { fmt.Fprintln(os.Stderr, "it is acme"); return 1 },
	"the log of the program": func(*testing.M) int { log.Print("it is acme"); return 3 },
	"a panic":                func(*testing.M) int { panic("it is acme") },
	"the page of the run":    func(m *testing.M) int { return m.Run() },
	"until it is killed":     func(*testing.M) int { fmt.Println("it is acme"); return killed() },
}

// killed ends this program as the system does when it has no memory left.
func killed() int {
	self, err := os.FindProcess(os.Getpid())
	if err == nil && self.Kill() == nil {
		select {}
	}
	return 0
}

func TestMain(m *testing.M) {
	says := ways[os.Getenv(way)]
	if says == nil {
		os.Exit(m.Run())
	}
	if door.Behind() {
		os.Exit(says(m))
	}
	code, err := door.Open(context.Background(), os.Stdout, func(said string) string { return strings.ReplaceAll(said, "acme", "(organization)") })
	if err != nil {
		fmt.Println(err)
		code = 9
	}
	os.Exit(code)
}

// TestSays is the test of the suites that have one.
func TestSays(t *testing.T) {
	if os.Getenv(way) != "" {
		summary.Tell(t, "it is acme")
	}
}

// The log of a run is for anybody to read, and a name that got there cannot be taken back.
func TestNothingPassesTheDoorAsItIs(t *testing.T) {
	for name, code := range map[string]int{"a line": 0, "a line with no end": 0, "a line in pieces": 0, "the standard error": 1,
		"the log of the program": 3, "a panic": 2, "the page of the run": 0, "until it is killed": 9} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			page := filepath.Join(t.TempDir(), "page")
			suite := exec.Command(os.Args[0], "-test.run=^TestSays$", "-test.v=test2json") // as go test -json
			suite.Env = append(os.Environ(), way+"="+name, "GITHUB_STEP_SUMMARY="+page)
			said, err := suite.CombinedOutput()
			if suite.ProcessState == nil {
				t.Fatal(err)
			}
			if got := suite.ProcessState.ExitCode(); got != code {
				t.Errorf("it ended with %d; want %d", got, code)
			}
			if strings.Contains(string(said), "acme") || !strings.Contains(string(said), "it is (organization)") {
				t.Errorf("it said %.400s", said)
			}
			if written, err := os.ReadFile(page); err == nil {
				t.Errorf("the page of the run has %s", written)
			}
		})
	}
}

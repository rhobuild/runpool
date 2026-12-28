// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestMain lets this program stand for the command.
func TestMain(m *testing.M) {
	if os.Getenv("GATE_TEST_CALL") == "1" {
		main()
		os.Exit(0) // a main that comes back may not run the tests, which start this program again
	}
	os.Exit(m.Run())
}

// needs writes how two jobs ended, as toJSON(needs) does.
func needs(test, review string) string {
	return fmt.Sprintf(`{"test":{"result":%q,"outputs":{}},"review":{"result":%q,"outputs":{"count":"2"}}}`, test, review)
}

func TestEachJobHasToPass(t *testing.T) {
	const flag = "-only-in-pull-request=review"
	for _, test := range []struct {
		name, needs, event string
		args               []string
		code               int
	}{
		{"each one passed", needs("success", "success"), "pull_request", []string{flag}, 0},
		{"one failed", needs("failure", "success"), "pull_request", []string{flag}, 1},
		{"one was skipped", needs("skipped", "success"), "merge_group", []string{flag}, 1},
		{"a job with no result", `{"test":{"outputs":{}}}`, "push", nil, 1},

		{"the job of a pull request, in the queue", needs("success", "skipped"), "merge_group", []string{flag}, 0},
		{"the job of a pull request, in one", needs("success", "skipped"), "pull_request", []string{flag}, 1},
		{"the job of a pull request that was cancelled", needs("success", "cancelled"), "push", []string{flag}, 1},
		{"no job is named", needs("success", "skipped"), "push", nil, 1},

		{"no event", needs("success", "skipped"), "", []string{flag}, 2},
		{"no job", "{}", "push", nil, 2},
		{"nothing to read", "", "push", nil, 2},
		{"a job that nobody needs", needs("success", "success"), "push", []string{"-only-in-pull-request=lint"}, 2},
		{"an argument", needs("success", "success"), "push", []string{"review"}, 2},
	} {
		env := map[string]string{"NEEDS": test.needs, "GITHUB_EVENT_NAME": test.event}
		var out strings.Builder
		if code := run(test.args, func(name string) string { return env[name] }, &out); code != test.code {
			t.Errorf("%s: it ended with %d and said %s", test.name, code, out.String())
		}
	}
}

// TestTheCommandEndsAsItsJobs: the workflow sees the code and nothing else.
func TestTheCommandEndsAsItsJobs(t *testing.T) {
	for result, code := range map[string]int{"success": 0, "failure": 1} {
		command := exec.Command(os.Args[0])
		command.Env = append(os.Environ(), "GATE_TEST_CALL=1", "NEEDS="+needs("success", result), "GITHUB_EVENT_NAME=push")
		out, err := command.CombinedOutput()
		if got := command.ProcessState.ExitCode(); got != code || !strings.Contains(string(out), result) {
			t.Errorf("after a %s it ended with %d and said %q, %v; want %d", result, got, out, err, code)
		}
	}
}

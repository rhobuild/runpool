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
	return fmt.Sprintf(`{
  "test": {
    "result": %q,
    "outputs": {}
  },
  "review": {
    "result": %q,
    "outputs": {
      "count": "2"
    }
  }
}`, test, review)
}

func TestEachJobHasToPass(t *testing.T) {
	const flag = "-only-in-pull-request=review"
	for _, test := range []struct {
		name, needs, event string
		args               []string
		code               int
		says               string // a line of what it says
	}{
		{"each one passed", needs("success", "success"), "pull_request", []string{flag}, 0, "review: success"},
		{"one failed", needs("failure", "success"), "pull_request", []string{flag}, 1, `::error::the job test ended as "failure" and did not pass`},
		{"one was cancelled", needs("cancelled", "success"), "merge_group", []string{flag}, 1, `::error::the job test ended as "cancelled" and did not pass`},
		{"one was skipped", needs("skipped", "success"), "merge_group", []string{flag}, 1, `::error::the job test ended as "skipped" and did not pass`},
		{"both did not pass", needs("skipped", "failure"), "push", []string{flag}, 1, `::error::the job review ended as "failure" and did not pass`},
		{"a result that GitHub has not today", needs("neutral", "success"), "push", []string{flag}, 1, `::error::the job test ended as "neutral" and did not pass`},
		{"a job with no result", `{"test":{"outputs":{}}}`, "push", nil, 1, `::error::the job test ended as "" and did not pass`},

		{"the job of a pull request, in the queue", needs("success", "skipped"), "merge_group", []string{flag}, 0, "review: skipped, since it judges a pull request alone"},
		{"the job of a pull request, on main", needs("success", "skipped"), "push", []string{flag}, 0, "test: success"},
		{"the job of a pull request, in one", needs("success", "skipped"), "pull_request", []string{flag}, 1, `::error::the job review ended as "skipped" and did not pass`},
		{"the job of a pull request that was cancelled", needs("success", "cancelled"), "push", []string{flag}, 1, `::error::the job review ended as "cancelled" and did not pass`},
		{"no job is named", needs("success", "skipped"), "push", nil, 1, `::error::the job review ended as "skipped" and did not pass`},

		{"no event", needs("success", "skipped"), "", []string{flag}, 2, "::error::the gate could not tell how the jobs ended: GITHUB_EVENT_NAME is not set"},
		{"no job", "{}", "push", nil, 2, "::error::the gate could not tell how the jobs ended: NEEDS has no job"},
		{"nothing to read", "", "push", nil, 2, "::error::the gate could not tell how the jobs ended: read NEEDS: EOF"},
		{"a job that nobody needs", needs("success", "success"), "push", []string{"-only-in-pull-request=lint"}, 2, "::error::the gate could not tell how the jobs ended: there is no job lint in NEEDS"},
		{"an argument", needs("success", "success"), "push", []string{"review"}, 2, `::error::the gate could not tell how the jobs ended: it takes no argument, and got ["review"]`},
		{"another flag", needs("success", "success"), "push", []string{"-any"}, 2, "flag provided but not defined: -any"},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := map[string]string{"NEEDS": test.needs, "GITHUB_EVENT_NAME": test.event}
			var out strings.Builder
			code := run(test.args, func(name string) string { return env[name] }, &out)
			if code != test.code || !strings.Contains("\n"+out.String(), "\n"+test.says+"\n") {
				t.Errorf("ended with %d and said\n%swant %d and %q", code, out.String(), test.code, test.says)
			}
		})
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

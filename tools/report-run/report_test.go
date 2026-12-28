// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// address is that of the API, and no computer has it.
const address = "https://github.test"

// repository answers as GitHub does for one repository: it holds the runs of one
// workflow, each with one job, and the issues that anybody opens.
type repository struct {
	runs   []string // the body that GitHub sends for each, by its number from 1
	issues []*stored
	refuse string // the one request that answers 403, as "GET /issues"
}

type stored struct {
	title, author string
	open          bool
	texts         []string // the description, then each comment
}

func (r *repository) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	path := strings.TrimPrefix(q.URL.Path, "/repos/rhobuild/runpool")
	if q.Header.Get("Authorization") != "Bearer a-token" || r.refuse == q.Method+" "+path {
		http.Error(w, `{"message":"Resource not accessible by integration"}`, http.StatusForbidden)
		return
	}
	var sent map[string]string
	if q.Method != http.MethodGet {
		if err := json.NewDecoder(q.Body).Decode(&sent); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	var number int
	switch {
	case path == "/actions/workflows/1/runs":
		fmt.Fprintf(w, `{"workflow_runs":[%s]}`, strings.Join(r.runs, ","))
	case strings.HasSuffix(path, "/jobs"):
		fmt.Fprint(w, `{"jobs":[{"name":"contract-tests","conclusion":"failure"},{"name":"a job that passed","conclusion":"success"}]}`)
	case scan(path, "/actions/runs/%d", &number):
		fmt.Fprint(w, r.runs[number-1])
	case q.Method == http.MethodGet && path == "/issues":
		shown := []map[string]any{}
		for i, one := range r.issues {
			if one.open && one.author == q.URL.Query().Get("creator") {
				shown = append(shown, map[string]any{"number": i + 1, "title": one.title})
			}
		}
		json.NewEncoder(w).Encode(shown)
	case path == "/issues":
		r.issues = append(r.issues, &stored{sent["title"], author, true, []string{sent["body"]}})
		fmt.Fprintf(w, `{"number":%d}`, len(r.issues))
	case scan(path, "/issues/%d/comments", &number):
		r.issues[number-1].texts = append(r.issues[number-1].texts, sent["body"])
		fmt.Fprint(w, `{}`)
	case q.Method == http.MethodPatch && scan(path, "/issues/%d", &number):
		r.issues[number-1].open = sent["state"] != "closed"
		fmt.Fprint(w, `{}`)
	default:
		http.NotFound(w, q)
	}
}

// RoundTrip hands a request to ServeHTTP with no connection between them.
func (r *repository) RoundTrip(q *http.Request) (*http.Response, error) {
	answer := httptest.NewRecorder()
	r.ServeHTTP(answer, q)
	return answer.Result(), nil
}

func scan(path, format string, number *int) bool {
	n, err := fmt.Sscanf(path, format, number)
	return n == 1 && err == nil && fmt.Sprintf(format, *number) == path
}

// finished adds a run that ended, in the form that GitHub sends.
func (r *repository) finished(event, branch, conclusion string) {
	r.runs = append(r.runs, fmt.Sprintf(`{"id":%d,"run_number":%[1]d,"workflow_id":1,"name":"w","event":%q,"head_branch":%q,"conclusion":%q,
		"status":"completed","created_at":"2026-12-21T15:47:05Z","html_url":"https://github.com/rhobuild/runpool/actions/runs/%[1]d"}`,
		len(r.runs)+1, event, branch, conclusion))
}

// opened are the issues that are open, by their numbers.
func (r *repository) opened() (numbers []int) {
	for i, one := range r.issues {
		if one.open {
			numbers = append(numbers, i+1)
		}
	}
	return numbers
}

func (r *repository) report(t *testing.T, id int64) error {
	t.Helper()
	_, err := report(t.Context(), github{client: &http.Client{Transport: r}, repository: address + "/repos/rhobuild/runpool", token: "a-token"}, id)
	return err
}

// TestAWorkflowHasOneIssueWhileItFails follows a workflow that fails twice, passes
// and fails again. A visitor has an issue of the same title, and another workflow has one
// too, and both stay as they are.
func TestAWorkflowHasOneIssueWhileItFails(t *testing.T) {
	r := &repository{issues: []*stored{{"w fails on main", "a-visitor", true, []string{"mine"}}, {"v fails on main", author, true, []string{"another"}}}}
	for i, step := range []struct {
		conclusion string
		opened     []int
		texts      int // of the last issue
	}{
		{"failure", []int{1, 2, 3}, 1},
		{"timed_out", []int{1, 2, 3}, 2},
		{"success", []int{1, 2}, 3},
		{"failure", []int{1, 2, 4}, 1},
	} {
		r.finished("schedule", "main", step.conclusion)
		if err := r.report(t, int64(i+1)); err != nil {
			t.Fatal(err)
		}
		last := r.issues[len(r.issues)-1].texts
		if got := r.opened(); !slices.Equal(got, step.opened) || len(last) != step.texts || !strings.Contains(last[len(last)-1], fmt.Sprint("/actions/runs/", i+1)) {
			t.Errorf("after run %d, a %s, the issues %v are open, and the last says %q", i+1, step.conclusion, got, last)
		}
	}
	if first := r.issues[2].texts[0]; !strings.Contains(first, "`contract-tests`: `failure`") || strings.Contains(first, "a job that passed") {
		t.Errorf("the issue does not name what failed, and that alone:\n%s", first)
	}
	if visitor, another := r.issues[0].texts, r.issues[1].texts; len(visitor) != 1 || len(another) != 1 {
		t.Errorf("it wrote on the issue of somebody else: %q, %q", visitor, another)
	}
}

// TestWhichRunsCount holds who may open the issue and who may close it.
func TestWhichRunsCount(t *testing.T) {
	for _, tc := range []struct {
		event, branch, conclusion string
		opens, closes             bool
	}{
		{"schedule", "main", "cancelled", true, false},
		{"push", "main", "failure", true, false},
		{"push", "main", "success", false, true},
		{"workflow_dispatch", "main", "success", false, true},
		{"workflow_dispatch", "main", "failure", false, false}, // whoever started it reads it
		{"workflow_dispatch", "fix/it", "success", false, false},
		{"pull_request", "main", "success", false, false}, // the branch of a fork may have the name
	} {
		for _, before := range []bool{false, true} {
			r := &repository{}
			if before {
				r.issues = []*stored{{"w fails on main", author, true, []string{"it failed"}}}
			}
			r.finished(tc.event, tc.branch, tc.conclusion)
			err := r.report(t, 1)
			if got, want := len(r.opened()) == 1, tc.opens || before && !tc.closes; got != want || err != nil {
				t.Errorf("after a %s by %s on %s an issue is open: %v, %v; want %v", tc.conclusion, tc.event, tc.branch, got, err, want)
			}
		}
	}
}

// TestAnOlderRunThatEndsLastSaysNothing: the runs of main do not wait for each
// other, and the issue has to say how the newest commit stands.
func TestAnOlderRunThatEndsLastSaysNothing(t *testing.T) {
	r := &repository{}
	r.finished("push", "main", "failure")
	r.finished("push", "main", "success")
	if err := r.report(t, 1); err != nil || len(r.issues) != 0 {
		t.Errorf("a run that a newer one overtook opened %d issues, %v", len(r.issues), err)
	}

	// A newer one that says nothing of main hides no failure.
	r = &repository{}
	r.finished("push", "main", "failure")
	r.finished("workflow_dispatch", "main", "failure")
	if err := r.report(t, 1); err != nil || len(r.issues) != 1 {
		t.Errorf("a failure before a run that says nothing opened %d issues, %v", len(r.issues), err)
	}
}

// TestMain makes the binary of the tests run as the command itself, in front of a
// repository with one failed run. The value is the request to refuse, or none.
func TestMain(m *testing.M) {
	if refuse := os.Getenv("REPORT_RUN_TEST_CALL"); refuse != "" {
		r := &repository{refuse: refuse}
		r.finished("schedule", "main", "failure")
		http.DefaultTransport = r
		main()
		return
	}
	os.Exit(m.Run())
}

// TestTheCommandEndsAsItsReport: a report that GitHub refused and that ends well is
// the silence that this command exists to end.
func TestTheCommandEndsAsItsReport(t *testing.T) {
	for refuse, want := range map[string]struct {
		says string
		ends int
	}{
		"none":                          {"opened #1", 0},
		"GET /actions/runs/1":           {"Resource not accessible by integration", 1},
		"GET /actions/workflows/1/runs": {"Resource not accessible by integration", 1},
		"GET /issues":                   {"Resource not accessible by integration", 1},
		"POST /issues":                  {"Resource not accessible by integration", 1},
	} {
		command := exec.Command(os.Args[0], "-repository", "rhobuild/runpool", "-run", "1")
		command.Env = append(os.Environ(), "REPORT_RUN_TEST_CALL="+refuse, "GITHUB_API_URL="+address, "GITHUB_TOKEN=a-token")
		out, _ := command.CombinedOutput()
		if got := command.ProcessState.ExitCode(); got != want.ends || !strings.Contains(string(out), want.says) {
			t.Errorf("with %q refused the command ended with %d and wrote %q", refuse, got, out)
		}
	}
}

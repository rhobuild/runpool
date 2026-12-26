package main

import (
	"cmp"
	"context"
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

const (
	token   = "a-token-of-the-test"
	address = "https://github.test" // of the API, and no computer has it
)

// repository answers as GitHub does for one repository: it holds the runs
// that a test gives it and the issues that anybody opens.
type repository struct {
	runs   map[string]string // the body that GitHub sends for a run
	jobs   map[string]string
	issues []*stored
	refuse string // the one request that answers 403, as "GET /issues"
}

type stored struct {
	title, author string
	open, pull    bool
	texts         []string // the description, then each comment
}

func (r *repository) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	if q.Header.Get("Authorization") != "Bearer "+token {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return
	}
	path := strings.TrimPrefix(q.URL.Path, "/repos/rhobuild/runpool")
	if r.refuse == q.Method+" "+path {
		http.Error(w, `{"message":"Resource not accessible by integration"}`, http.StatusForbidden)
		return
	}
	var number int
	var sent map[string]string
	if q.Method != http.MethodGet {
		if err := json.NewDecoder(q.Body).Decode(&sent); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if workflow, ok := strings.CutPrefix(path, "/actions/workflows/"); ok && q.Method == http.MethodGet {
		fmt.Fprint(w, r.runsOf(strings.TrimSuffix(workflow, "/runs"), q.URL.Query()))
		return
	}
	run, isJobs := strings.CutSuffix(strings.TrimPrefix(path, "/actions/runs/"), "/jobs")
	switch {
	case q.Method == http.MethodGet && isJobs:
		fmt.Fprint(w, r.jobs[run])
	case q.Method == http.MethodGet && r.runs[run] != "":
		fmt.Fprint(w, r.runs[run])
	case q.Method == http.MethodGet && path == "/issues":
		r.list(w, q)
	case q.Method == http.MethodPost && path == "/issues":
		r.issues = append(r.issues, &stored{title: sent["title"], author: author, open: true, texts: []string{sent["body"]}})
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"number":%d}`, len(r.issues))
	case q.Method == http.MethodPost && scan(path, "/issues/%d/comments", &number):
		r.issues[number-1].texts = append(r.issues[number-1].texts, sent["body"])
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{}`)
	case q.Method == http.MethodPatch && scan(path, "/issues/%d", &number):
		r.issues[number-1].open = sent["state"] != "closed"
		fmt.Fprint(w, `{}`)
	default:
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
	}
}

// RoundTrip hands a request to ServeHTTP with no connection between them, so
// what these tests say never depends on the free ports of the computer.
func (r *repository) RoundTrip(q *http.Request) (*http.Response, error) {
	if err := q.Context().Err(); err != nil {
		return nil, err // as a connection does once its time has ended
	}
	if got := q.URL.Scheme + "://" + q.URL.Host; got != address {
		return nil, fmt.Errorf("a request to %s, and the API is at %s", got, address)
	}
	answer := httptest.NewRecorder()
	r.ServeHTTP(answer, q)
	return answer.Result(), nil
}

func scan(path, format string, number *int) bool {
	n, err := fmt.Sscanf(path, format, number)
	return n == 1 && err == nil && fmt.Sprintf(format, *number) == path
}

// list filters and pages as GitHub does, the newest first. With no state
// asked for, GitHub gives the open ones.
func (r *repository) list(w http.ResponseWriter, q *http.Request) {
	var size, page int
	fmt.Sscan(q.URL.Query().Get("per_page"), &size)
	fmt.Sscan(q.URL.Query().Get("page"), &page)
	state := cmp.Or(q.URL.Query().Get("state"), "open")
	matched := []map[string]any{}
	for i, one := range slices.Backward(r.issues) {
		if state != "all" && one.open != (state == "open") || one.author != q.URL.Query().Get("creator") {
			continue
		}
		shown := map[string]any{"number": i + 1, "title": one.title}
		if one.pull {
			shown["pull_request"] = map[string]string{"url": "https://api.github.com/pull"}
		}
		matched = append(matched, shown)
	}
	from := min((page-1)*size, len(matched))
	json.NewEncoder(w).Encode(matched[from:min(from+size, len(matched))])
}

// finished adds a run that ended, in the form that GitHub sends.
func (r *repository) finished(id, workflow, event, branch, conclusion string) {
	if r.runs == nil {
		r.runs, r.jobs = map[string]string{}, map[string]string{}
	}
	r.runs[id] = fmt.Sprintf(`{"id":%s,"run_number":%[1]s,"workflow_id":%d,"name":%q,"event":%q,"head_branch":%q,"conclusion":%q,"status":"completed",
		"head_sha":"f1a2ab328374b76d348cf4e7a010c1988e6cb290","created_at":"2026-12-21T15:47:05Z",
		"html_url":"https://github.com/rhobuild/runpool/actions/runs/%[1]s"}`, id, len(workflow), workflow, event, branch, conclusion)
	r.jobs[id] = fmt.Sprintf(`{"jobs":[{"name":"runner scale set API","conclusion":%q},
		{"name":"a job that passed","conclusion":"success"},{"name":"a job not asked for","conclusion":"skipped"}]}`, conclusion)
}

func (r *repository) opened() (numbers []int) {
	for i, one := range r.issues {
		if one.open {
			numbers = append(numbers, i+1)
		}
	}
	return numbers
}

func at(r *repository) github {
	return github{client: &http.Client{Transport: r}, repository: address + "/repos/rhobuild/runpool", token: token}
}

func mustReport(t *testing.T, gh github, id int64) string {
	t.Helper()
	done, err := report(context.Background(), gh, id)
	if err != nil {
		t.Fatalf("report of run %d: %v", id, err)
	}
	return done
}

// TestAWorkflowHasOneIssueWhileItFails follows a workflow that fails twice,
// passes and fails again, beside another one that fails too.
func TestAWorkflowHasOneIssueWhileItFails(t *testing.T) {
	r := &repository{}
	gh := at(r)

	r.finished("1", "contracts", "schedule", "main", "failure")
	mustReport(t, gh, 1)
	if got := r.opened(); !slices.Equal(got, []int{1}) {
		t.Fatalf("after one failure the open issues are %v, want the first alone", got)
	}
	first := r.issues[0]
	if first.title != "contracts fails on main" {
		t.Errorf("title = %q", first.title)
	}
	for _, want := range []string{"/actions/runs/1", "2026-12-21", "`runner scale set API`: `failure`"} {
		if !strings.Contains(first.texts[0], want) {
			t.Errorf("the issue does not say %q:\n%s", want, first.texts[0])
		}
	}
	for _, not := range []string{"a job that passed", "a job not asked for"} {
		if strings.Contains(first.texts[0], not) {
			t.Errorf("the issue names %q, which did not fail:\n%s", not, first.texts[0])
		}
	}

	r.finished("2", "contracts", "schedule", "main", "timed_out")
	mustReport(t, gh, 2)
	if got := r.opened(); !slices.Equal(got, []int{1}) {
		t.Fatalf("after a second failure the open issues are %v, want the first alone", got)
	}
	if len(first.texts) != 2 || !strings.Contains(first.texts[1], "/actions/runs/2") {
		t.Fatalf("the second failure is not on the issue: %q", first.texts)
	}

	r.finished("3", "integration", "schedule", "main", "failure")
	mustReport(t, gh, 3)
	r.finished("4", "contracts", "schedule", "main", "success")
	mustReport(t, gh, 4)
	if got := r.opened(); !slices.Equal(got, []int{2}) {
		t.Fatalf("once contracts passes the open issues are %v, want that of integration alone", got)
	}
	if len(first.texts) != 3 || !strings.Contains(first.texts[2], "/actions/runs/4") {
		t.Errorf("nothing on the issue says what closed it: %q", first.texts)
	}

	r.finished("5", "contracts", "push", "main", "failure")
	mustReport(t, gh, 5)
	if got := r.opened(); !slices.Equal(got, []int{2, 3}) {
		t.Errorf("a failure after a success left open %v, want an issue of its own", got)
	}
}

// TestWhichRunsCount holds who may open the issue and who may close it.
func TestWhichRunsCount(t *testing.T) {
	for name, tc := range map[string]struct {
		event, branch, conclusion string
		opens, closes             bool
	}{
		"a scheduled failure opens":                 {"schedule", "main", "failure", true, false},
		"a scheduled run that GitHub never started": {"schedule", "main", "startup_failure", true, false},
		"a scheduled run that was cancelled":        {"schedule", "main", "cancelled", true, false},
		"a scheduled run that judged nothing":       {"schedule", "main", "skipped", true, false},
		"a scheduled success closes":                {"schedule", "main", "success", false, true},
		"the push that repairs it closes":           {"push", "main", "success", false, true},
		"a run by hand that passes closes":          {"workflow_dispatch", "main", "success", false, true},
		"a change that breaks main opens":           {"push", "main", "failure", true, false},
		"a run of a change that was cancelled":      {"push", "main", "cancelled", true, false},
		"a run by hand that fails is read":          {"workflow_dispatch", "main", "failure", false, false},
		"a pull request from a fork's main":         {"pull_request", "main", "success", false, false},
		"a run by hand of another branch":           {"workflow_dispatch", "fix/it", "success", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			for _, before := range []bool{false, true} {
				r := &repository{}
				if before {
					r.issues = []*stored{{title: "w fails on main", author: author, open: true, texts: []string{"it failed"}}}
				}
				r.finished("7", "w", tc.event, tc.branch, tc.conclusion)
				mustReport(t, at(r), 7)

				want := tc.opens || before && !tc.closes
				if got := len(r.opened()) == 1; got != want {
					t.Errorf("with an issue open before = %v, one is open after = %v, want %v", before, got, want)
				}
				if before && !tc.opens && !tc.closes && len(r.issues[0].texts) != 1 {
					t.Errorf("it wrote on the issue: %q", r.issues[0].texts)
				}
			}
		})
	}
}

// TestSomebodyElsesIssueIsLeftAlone: the repository is public, and a title
// is easy to copy.
func TestSomebodyElsesIssueIsLeftAlone(t *testing.T) {
	const title = "w fails on main"
	r := &repository{issues: []*stored{
		{title: title, author: "a-visitor", open: true, texts: []string{"mine"}},
		{title: title, author: author, open: true, pull: true, texts: []string{"a pull request"}},
	}}
	gh := at(r)
	r.finished("8", "w", "schedule", "main", "failure")
	mustReport(t, gh, 8)
	r.finished("9", "w", "schedule", "main", "success")
	mustReport(t, gh, 9)
	if got := r.opened(); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("open after a failure and a success: %v, want the two that are not ours", got)
	}
	for _, one := range r.issues[:2] {
		if len(one.texts) != 1 {
			t.Errorf("it wrote on the one of %s: %q", one.author, one.texts)
		}
	}
}

// TestTheIssueIsFoundBeyondTheFirstPage: a second issue is what a search
// that stops early makes.
func TestTheIssueIsFoundBeyondTheFirstPage(t *testing.T) {
	r := &repository{issues: []*stored{{title: "w fails on main", author: author, open: true, texts: []string{"it failed"}}}}
	for i := range 2 * pageSize {
		r.issues = append(r.issues, &stored{title: fmt.Sprint("another ", i), author: author, open: true})
	}
	r.finished("10", "w", "schedule", "main", "failure")
	mustReport(t, at(r), 10)
	if len(r.issues) != 2*pageSize+1 || len(r.issues[0].texts) != 2 {
		t.Errorf("%d issues, and the workflow's own has %q; want no new one and a comment", len(r.issues), r.issues[0].texts)
	}
}

// TestARunWithNoFailedJobSaysSo: GitHub can end a run before any job starts,
// and an issue that names nothing reads as a fault of the report.
func TestARunWithNoFailedJobSaysSo(t *testing.T) {
	r := &repository{}
	r.finished("10", "w", "schedule", "main", "startup_failure")
	r.jobs["10"] = `{"jobs":[]}`
	mustReport(t, at(r), 10)
	if text := r.issues[0].texts[0]; !strings.Contains(text, "No job reports a failure") {
		t.Errorf("the issue does not say that no job failed:\n%s", text)
	}
}

// TestARefusalIsAFailure: a report that GitHub refused and that ends well
// is the silence that this command exists to end.
func TestARefusalIsAFailure(t *testing.T) {
	const failure, success = "failure", "success"
	for _, tc := range []struct {
		refuse, conclusion string
		before             bool // an issue is open already
	}{
		{"GET /actions/runs/11", failure, false},
		{"GET /actions/workflows/1/runs", failure, false},
		{"GET /actions/workflows/1/runs", success, true},
		{"GET /issues", failure, true},
		{"GET /actions/runs/11/jobs", failure, false},
		{"POST /issues", failure, false},
		{"POST /issues/1/comments", failure, true},
		{"POST /issues/1/comments", success, true},
		{"PATCH /issues/1", success, true},
	} {
		t.Run(tc.refuse+" after a "+tc.conclusion, func(t *testing.T) {
			r := &repository{refuse: tc.refuse}
			if tc.before {
				r.issues = []*stored{{title: "w fails on main", author: author, open: true, texts: []string{"it failed"}}}
			}
			r.finished("11", "w", "schedule", "main", tc.conclusion)
			_, err := report(context.Background(), at(r), 11)
			if err == nil || !strings.Contains(err.Error(), "Resource not accessible by integration") {
				t.Errorf("report = %v, want an error with GitHub's own words", err)
			}
			if got := len(r.opened()) == 1; got != tc.before {
				t.Errorf("an issue is open after the refusal = %v, want %v as before", got, tc.before)
			}
		})
	}
}

func TestAnUnfinishedRunIsRefused(t *testing.T) {
	r := &repository{runs: map[string]string{
		"13": `{"id":13,"name":"w","event":"schedule","head_branch":"main","status":"in_progress","conclusion":null}`,
	}}
	if _, err := report(context.Background(), at(r), 13); err == nil || !strings.Contains(err.Error(), "in_progress") {
		t.Errorf("report = %v, want an error that says in_progress", err)
	}
}

// asCommand makes the test binary run as the command itself, in front of a
// repository with one failed run. Its value is the request to refuse, or none.
const asCommand = "REPORT_RUN_AS_COMMAND"

func TestMain(m *testing.M) {
	if refuse := os.Getenv(asCommand); refuse != "" {
		r := &repository{refuse: refuse}
		r.finished("14", "w", "schedule", "main", "failure")
		http.DefaultTransport = r
		main()
		return
	}
	os.Exit(m.Run())
}

// TestTheCommandEndsAsItsReport: the workflow sees the exit code and nothing
// else.
func TestTheCommandEndsAsItsReport(t *testing.T) {
	for _, tc := range []struct {
		refuse, says string
		ends         int
	}{
		{"none", "opened #1", 0},
		{"POST /issues", "Resource not accessible by integration", 1},
	} {
		command := exec.Command(os.Args[0], "-repository", "rhobuild/runpool", "-run", "14")
		command.Env = append(os.Environ(), asCommand+"="+tc.refuse, "GITHUB_API_URL="+address, "GITHUB_TOKEN="+token)
		out, _ := command.CombinedOutput()
		if got := command.ProcessState.ExitCode(); got != tc.ends || !strings.Contains(string(out), tc.says) {
			t.Errorf("with %q refused the command ended with %d and wrote %q, want %d and %q", tc.refuse, got, out, tc.ends, tc.says)
		}
	}
}

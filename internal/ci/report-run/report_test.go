package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const token = "a-token-of-the-test"

// repository answers as GitHub does for one repository: it holds the runs
// that a test gives it and the issues that anybody opens.
type repository struct {
	runs   map[string]string // the body that GitHub sends for a run
	jobs   map[string]string
	issues []*stored
	refuse string // a path that answers 403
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
	if r.refuse != "" && strings.HasPrefix(path, r.refuse) && q.Method != http.MethodGet {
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

func scan(path, format string, number *int) bool {
	n, err := fmt.Sscanf(path, format, number)
	return n == 1 && err == nil && fmt.Sprintf(format, *number) == path
}

// list filters and pages as GitHub does, the newest first.
func (r *repository) list(w http.ResponseWriter, q *http.Request) {
	var size, page int
	fmt.Sscan(q.URL.Query().Get("per_page"), &size)
	fmt.Sscan(q.URL.Query().Get("page"), &page)
	matched := []map[string]any{}
	for i, one := range slices.Backward(r.issues) {
		if !one.open || one.author != q.URL.Query().Get("creator") {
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
	r.runs[id] = fmt.Sprintf(`{"id":%s,"name":%q,"event":%q,"head_branch":%q,"conclusion":%q,"status":"completed",
		"head_sha":"f1a2ab328374b76d348cf4e7a010c1988e6cb290","created_at":"2026-12-21T15:47:05Z",
		"html_url":"https://github.com/rhobuild/runpool/actions/runs/%s"}`, id, workflow, event, branch, conclusion, id)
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

func at(t *testing.T, r *repository) github {
	t.Helper()
	server := httptest.NewServer(r)
	t.Cleanup(server.Close)
	return github{client: server.Client(), repository: server.URL + "/repos/rhobuild/runpool", token: token}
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
	r.finished("1", "contracts", "schedule", "main", "failure")
	r.finished("2", "contracts", "schedule", "main", "timed_out")
	r.finished("3", "integration", "schedule", "main", "failure")
	r.finished("4", "contracts", "schedule", "main", "success")
	r.finished("5", "contracts", "schedule", "main", "failure")
	gh := at(t, r)

	mustReport(t, gh, 1)
	if got := r.opened(); !slices.Equal(got, []int{1}) {
		t.Fatalf("after one failure the open issues are %v, want the first alone", got)
	}
	first := r.issues[0]
	if first.title != "contracts fails on its schedule" {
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

	mustReport(t, gh, 2)
	if got := r.opened(); !slices.Equal(got, []int{1}) {
		t.Fatalf("after a second failure the open issues are %v, want the first alone", got)
	}
	if len(first.texts) != 2 || !strings.Contains(first.texts[1], "/actions/runs/2") {
		t.Fatalf("the second failure is not on the issue: %q", first.texts)
	}

	mustReport(t, gh, 3)
	mustReport(t, gh, 4)
	if got := r.opened(); !slices.Equal(got, []int{2}) {
		t.Fatalf("once contracts passes the open issues are %v, want that of integration alone", got)
	}
	if len(first.texts) != 3 || !strings.Contains(first.texts[2], "/actions/runs/4") {
		t.Errorf("nothing on the issue says what closed it: %q", first.texts)
	}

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
		"a push that fails is read by its author":   {"push", "main", "failure", false, false},
		"a run by hand that fails is read too":      {"workflow_dispatch", "main", "failure", false, false},
		"a pull request from a fork's main":         {"pull_request", "main", "success", false, false},
		"a run by hand of another branch":           {"workflow_dispatch", "fix/it", "success", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			for _, before := range []bool{false, true} {
				r := &repository{}
				if before {
					r.issues = []*stored{{title: "w fails on its schedule", author: author, open: true, texts: []string{"it failed"}}}
				}
				r.finished("7", "w", tc.event, tc.branch, tc.conclusion)
				mustReport(t, at(t, r), 7)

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
	const title = "w fails on its schedule"
	r := &repository{issues: []*stored{
		{title: title, author: "a-visitor", open: true, texts: []string{"mine"}},
		{title: title, author: author, open: true, pull: true, texts: []string{"a pull request"}},
	}}
	r.finished("8", "w", "schedule", "main", "failure")
	r.finished("9", "w", "schedule", "main", "success")
	gh := at(t, r)
	mustReport(t, gh, 8)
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
	r := &repository{issues: []*stored{{title: "w fails on its schedule", author: author, open: true, texts: []string{"it failed"}}}}
	for i := range 2 * pageSize {
		r.issues = append(r.issues, &stored{title: fmt.Sprint("another ", i), author: author, open: true})
	}
	r.finished("10", "w", "schedule", "main", "failure")
	mustReport(t, at(t, r), 10)
	if len(r.issues) != 2*pageSize+1 || len(r.issues[0].texts) != 2 {
		t.Errorf("%d issues, and the workflow's own has %q; want no new one and a comment", len(r.issues), r.issues[0].texts)
	}
}

// TestARefusalIsAFailure: a report that GitHub refused and that ends well
// is the silence that this command exists to end.
func TestARefusalIsAFailure(t *testing.T) {
	r := &repository{refuse: "/issues"}
	r.finished("11", "w", "schedule", "main", "failure")
	r.finished("12", "w", "schedule", "main", "success")
	r.runs["13"] = `{"id":13,"name":"w","event":"schedule","head_branch":"main","status":"in_progress","conclusion":null}`
	gh := at(t, r)
	for id, want := range map[int64]string{
		11: "Resource not accessible by integration",
		13: "in_progress",
		14: "404",
	} {
		if _, err := report(context.Background(), gh, id); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("report of run %d = %v, want an error that says %q", id, err, want)
		}
	}

	r.issues = []*stored{{title: "w fails on its schedule", author: author, open: true}}
	if _, err := report(context.Background(), gh, 12); err == nil {
		t.Error("a refused comment was taken for a closed issue")
	}
	if len(r.opened()) != 1 {
		t.Error("the issue closed with nothing that says why")
	}
}

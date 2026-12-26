package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// author is who an issue made with a workflow's own token belongs to.
const author = "github-actions[bot]"

// pageSize is the most that GitHub gives in one answer.
const pageSize = 100

// github is the REST API of one repository.
type github struct {
	client     *http.Client
	repository string // its address, up to and with owner/name
	token      string
}

type run struct {
	ID         int64     `json:"id"`
	Number     int64     `json:"run_number"` // in its workflow, in the order in which they began
	Workflow   string    `json:"name"`
	WorkflowID int64     `json:"workflow_id"`
	Event      string    `json:"event"`
	Branch     string    `json:"head_branch"`
	Commit     string    `json:"head_sha"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	Address    string    `json:"html_url"`
	Created    time.Time `json:"created_at"`
}

type job struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
}

type issue struct {
	Number      int             `json:"number"`
	Title       string          `json:"title"`
	PullRequest json.RawMessage `json:"pull_request"` // GitHub lists these as issues too
}

func (g github) run(ctx context.Context, id int64) (run, error) {
	var got run
	return got, g.call(ctx, http.MethodGet, fmt.Sprintf("/actions/runs/%d", id), nil, &got)
}

// finishedSince gives the finished runs of the branch of r, of its workflow,
// that began with it or after it: the newest ones, as many as one answer has.
func (g github) finishedSince(ctx context.Context, r run) ([]run, error) {
	var got struct {
		Runs []run `json:"workflow_runs"`
	}
	ask := url.Values{
		"branch":   {r.Branch},
		"status":   {"completed"},
		"created":  {">=" + r.Created.UTC().Format(time.RFC3339)},
		"per_page": {fmt.Sprint(pageSize)},
	}
	path := fmt.Sprintf("/actions/workflows/%d/runs?%s", r.WorkflowID, ask.Encode())
	return got.Runs, g.call(ctx, http.MethodGet, path, nil, &got)
}

func (g github) jobs(ctx context.Context, id int64) ([]job, error) {
	var got struct {
		Jobs []job `json:"jobs"`
	}
	path := fmt.Sprintf("/actions/runs/%d/jobs?per_page=%d", id, pageSize)
	return got.Jobs, g.call(ctx, http.MethodGet, path, nil, &got)
}

// openIssue is the number of the open issue of this title that a workflow
// made, or 0. Anybody may open one with the same title, and that one is
// neither written to nor closed.
func (g github) openIssue(ctx context.Context, title string) (int, error) {
	for page := 1; ; page++ {
		var got []issue
		path := fmt.Sprintf("/issues?state=open&creator=%s&per_page=%d&page=%d",
			url.QueryEscape(author), pageSize, page)
		if err := g.call(ctx, http.MethodGet, path, nil, &got); err != nil {
			return 0, err
		}
		for _, one := range got {
			if one.Title == title && one.PullRequest == nil {
				return one.Number, nil
			}
		}
		if len(got) < pageSize {
			return 0, nil
		}
	}
}

func (g github) open(ctx context.Context, title, body string) (int, error) {
	var got issue
	err := g.call(ctx, http.MethodPost, "/issues", map[string]string{"title": title, "body": body}, &got)
	return got.Number, err
}

func (g github) comment(ctx context.Context, number int, body string) error {
	path := fmt.Sprintf("/issues/%d/comments", number)
	return g.call(ctx, http.MethodPost, path, map[string]string{"body": body}, nil)
}

func (g github) close(ctx context.Context, number int) error {
	path := fmt.Sprintf("/issues/%d", number)
	return g.call(ctx, http.MethodPatch, path,
		map[string]string{"state": "closed", "state_reason": "completed"}, nil)
}

// call sends one request. An answer that is not a success is an error with
// GitHub's own words.
func (g github) call(ctx context.Context, method, path string, send, receive any) error {
	var body io.Reader
	if send != nil {
		encoded, err := json.Marshal(send)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, g.repository+path, body)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("Authorization", "Bearer "+g.token)
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	response, err := g.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(response.Body, 10<<20))
	if err != nil {
		return err
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return fmt.Errorf("%s %s: %s: %s", method, path, response.Status, bytes.TrimSpace(answer))
	}
	if receive == nil {
		return nil
	}
	if err := json.Unmarshal(answer, receive); err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	return nil
}

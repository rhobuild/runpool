// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
)

// answers is a GitHub that gives one answer after the other, and then the last one.
type answers struct {
	asked []string
	give  []string // the body of a success, or an error with a word before it
}

func (a *answers) RoundTrip(request *http.Request) (*http.Response, error) {
	now := a.give[min(len(a.asked), len(a.give)-1)]
	a.asked = append(a.asked, request.URL.String()+" "+request.Header.Get("Authorization"))
	response := &http.Response{Status: "200 OK", StatusCode: http.StatusOK, Request: request}
	if why, lost := strings.CutPrefix(now, "lost "); lost {
		return nil, errors.New(why)
	}
	if why, refused := strings.CutPrefix(now, "refused "); refused {
		response.Status, response.StatusCode, now = "403 Forbidden", http.StatusForbidden, why
	}
	response.Body = io.NopCloser(strings.NewReader(now))
	return response, nil
}

// TestTheLastRunIsToldOrThereIsNone: what GitHub does not say is an error, since a
// statement with no run says that there is none.
func TestTheLastRunIsToldOrThereIsNone(t *testing.T) {
	const one = `{"total_count": 9, "workflow_runs": [{"id": 7, "html_url": "https://example.test/7", "head_sha": "2222",
		"status": "completed", "conclusion": "failure", "run_started_at": "2026-12-21T06:00:00Z", "updated_at": "2027-03-24T06:00:00Z"}]}`
	run := &Run{URL: "https://example.test/7", Commit: "2222", Conclusion: "failure", Started: "2026-12-21T06:00:00Z"}
	const none, address = `{"total_count": 0, "workflow_runs": []}`,
		"https://api.example.test/repos/a/b/actions/workflows/contracts-github-actions.yml/runs?branch=main&status=completed&per_page=1 Bearer t"
	for name, test := range map[string]struct {
		give  []string
		want  *Run
		asked int
		err   string
	}{
		"one that failed":           {[]string{one}, run, 1, ""},
		"none":                      {[]string{none}, nil, 1, ""},
		"one after an answer lost":  {[]string{"lost the network is down", "refused slow down", one}, run, 3, ""},
		"GitHub refuses each time":  {[]string{"refused no"}, nil, 3, "after 3 tries: GitHub answers 403 Forbidden: no"},
		"an answer without a list":  {[]string{`{"message": "moved"}`}, nil, 3, "after 3 tries: the answer of GitHub has no list of runs"},
		"an answer that is no JSON": {[]string{"<html>"}, nil, 3, "after 3 tries: read the runs of contracts-github-actions.yml: "},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gitHub := &answers{give: test.give}
				got, err := lastRun(t.Context(), &http.Client{Transport: gitHub}, "https://api.example.test", "a/b", "t")
				if !reflect.DeepEqual(got, test.want) {
					t.Errorf("it gives %+v, want %+v", got, test.want)
				}
				if err == nil && test.err != "" || err != nil && (test.err == "" || !strings.HasPrefix(err.Error(), test.err)) {
					t.Errorf("it says %v, want %s", err, test.err)
				}
				if len(gitHub.asked) != test.asked || gitHub.asked[0] != address {
					t.Errorf("it asked %q", gitHub.asked)
				}
			})
		})
	}
}

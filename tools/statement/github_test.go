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

// answer is a GitHub that says the same each time, of the last run on main that ended.
type answer struct {
	code int
	body string
}

func (a answer) RoundTrip(q *http.Request) (*http.Response, error) {
	const last = "https://api.example.test/repos/a/b/actions/workflows/github-contract-tests.yml/runs?branch=main&status=completed&per_page=1"
	if got := q.URL.String(); got != last {
		return nil, errors.New("it asked for another run, " + got)
	}
	return &http.Response{Status: http.StatusText(a.code), StatusCode: a.code, Body: io.NopCloser(strings.NewReader(a.body))}, nil
}

// TestTheLastRunIsToldOrThereIsNone: what GitHub does not say is an error, since a
// statement with no run says that there is none.
func TestTheLastRunIsToldOrThereIsNone(t *testing.T) {
	const one = `{"total_count": 9, "workflow_runs": [{"id": 7, "html_url": "https://example.test/7", "head_sha": "2222",
		"status": "completed", "conclusion": "failure", "run_started_at": "2026-12-21T06:00:00Z"}]}`
	for name, test := range map[string]struct {
		gives answer
		want  *Run
		fails bool
	}{
		"one that failed":        {answer{200, one}, &Run{URL: "https://example.test/7", Commit: "2222", Conclusion: "failure", Started: "2026-12-21T06:00:00Z"}, false},
		"none":                   {answer{200, `{"total_count": 0, "workflow_runs": []}`}, nil, false},
		"GitHub refuses":         {answer{403, `{"workflow_runs": []}`}, nil, true},
		"an answer with no list": {answer{200, `{"message": "moved"}`}, nil, true},
		"no answer of GitHub":    {answer{200, "<html>"}, nil, true},
	} {
		synctest.Test(t, func(t *testing.T) {
			got, err := lastRun(t.Context(), &http.Client{Transport: test.gives}, "https://api.example.test", "a/b", "t")
			if !reflect.DeepEqual(got, test.want) || (err != nil) != test.fails {
				t.Errorf("%s: it gives %+v, %v", name, got, err)
			}
		})
	}
}

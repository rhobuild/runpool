// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"cmp"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// runsOf lists the runs of a workflow as GitHub does, the newest first, by the
// filters of the address.
func (r *repository) runsOf(workflow string, ask url.Values) string {
	var found []run
	for _, body := range r.runs {
		var one run
		if err := json.Unmarshal([]byte(body), &one); err != nil {
			return err.Error()
		}
		since, ranged := strings.CutPrefix(ask.Get("created"), ">=")
		from, err := time.Parse(time.RFC3339, since)
		if ranged && err == nil && strconv.FormatInt(one.WorkflowID, 10) == workflow &&
			one.Branch == ask.Get("branch") && one.Status == ask.Get("status") && !one.Created.Before(from) {
			found = append(found, one)
		}
	}
	slices.SortFunc(found, func(a, b run) int { return cmp.Compare(b.Number, a.Number) })
	size, _ := strconv.Atoi(ask.Get("per_page"))
	text, err := json.Marshal(map[string]any{"total_count": len(found), "workflow_runs": found[:min(size, len(found))]})
	if err != nil {
		return err.Error()
	}
	return string(text)
}

// TestAnOlderRunThatEndsLastSaysNothing: the runs of main do not wait for each
// other, and the issue has to say how the newest commit stands.
func TestAnOlderRunThatEndsLastSaysNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		workflow, event, branch, conclusion string // of run 22, the newer one
		older                               string // how run 21 ended
		before, after                       bool   // an issue is open
	}{
		"the newer one passed and the older failed":       {"w", "push", "main", "success", "failure", false, false},
		"the newer one failed and the older passed":       {"w", "push", "main", "failure", "success", true, true},
		"a newer one of its schedule":                     {"w", "schedule", "main", "success", "failure", false, false},
		"a newer one by hand that failed decides none":    {"w", "workflow_dispatch", "main", "failure", "failure", false, true},
		"a newer one of a fork decides none":              {"w", "pull_request", "main", "success", "failure", false, true},
		"a newer one of another branch decides none":      {"w", "workflow_dispatch", "fix/it", "success", "failure", false, true},
		"a newer one of another workflow decides none":    {"another", "push", "main", "success", "failure", false, true},
		"a newer one of another workflow keeps none open": {"another", "push", "main", "failure", "success", true, false},
	} {
		t.Run(name, func(t *testing.T) {
			r := &repository{}
			if tc.before {
				r.issues = []*stored{{title: "w fails on main", author: author, open: true, texts: []string{"it failed"}}}
			}
			r.finished("21", "w", "push", "main", tc.older)
			r.finished("22", tc.workflow, tc.event, tc.branch, tc.conclusion)
			said := mustReport(t, at(r), 21)
			if got := len(r.opened()) == 1; got != tc.after {
				t.Errorf("an issue is open = %v, want %v; it said %q", got, tc.after, said)
			}
		})
	}
}

// TestTheNewestRunIsNotOvertakenByAnOlderOne: the two may begin in one second.
func TestTheNewestRunIsNotOvertakenByAnOlderOne(t *testing.T) {
	r := &repository{}
	r.finished("21", "w", "push", "main", "success")
	r.finished("22", "w", "push", "main", "failure")
	mustReport(t, at(r), 22)
	if got := r.opened(); !slices.Equal(got, []int{1}) {
		t.Errorf("open after the newest run failed: %v, want one", got)
	}
}

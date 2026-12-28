// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rest_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// A run may have more jobs than GitHub tells in one answer. The ones that are
// missing would pass for jobs that nobody queued.
func TestAListIsReadToItsEnd(t *testing.T) {
	for name, test := range map[string]struct {
		total int
		grows int   // by how many, with each page
		pages []int // how many jobs each has
		asked int   // that GitHub is asked for
		fails bool
	}{
		"one page":              {total: 2, pages: []int{2}, asked: 1},
		"nothing":               {total: 0, pages: []int{0}, asked: 1},
		"a full page alone":     {total: 100, pages: []int{100}, asked: 1},
		"three pages":           {total: 256, pages: []int{100, 100, 56}, asked: 3},
		"it comes short":        {total: 3, pages: []int{2, 0}, asked: 2, fails: true},
		"it gives one too many": {total: 3, pages: []int{2, 2}, asked: 2, fails: true},
		"it grows meanwhile":    {total: 150, grows: 1, pages: []int{100, 51}, asked: 2, fails: true},
		"it shrinks meanwhile":  {total: 150, grows: -1, pages: []int{100, 49}, asked: 2, fails: true},
		"its second page fails": {total: 101, pages: []int{100}, asked: 2, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			var asked int
			c := github(t, rest.Fixed("a-token"), func(w http.ResponseWriter, r *http.Request) {
				asked++
				if got := r.URL.Query().Get("page"); got != fmt.Sprint(asked) {
					t.Errorf("request %d was for the page %s", asked, got)
				}
				if asked > len(test.pages) {
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				jobs := strings.TrimSuffix(strings.Repeat(`{"name":"one"},`, test.pages[asked-1]), ",")
				fmt.Fprintf(w, `{"total_count":%d,"jobs":[%s]}`, test.total+test.grows*(asked-1), jobs)
			})
			jobs, err := c.Jobs(t.Context(), repository, run)
			if (err != nil) != test.fails || err == nil && len(jobs) != test.total {
				t.Errorf("it gave %d jobs of %d, and %v", len(jobs), test.total, err)
			}
			if asked != test.asked {
				t.Errorf("it asked for %d pages; want %d", asked, test.asked)
			}
		})
	}
}

// Each kind of list has its own part of a page, and none may keep the last page alone.
func TestTheGroupsOfEveryPageAreRead(t *testing.T) {
	c := github(t, rest.Fixed("a-token"), func(w http.ResponseWriter, r *http.Request) {
		pages := map[string]string{"1": `{"id":7}`, "2": `{"id":8}`} // and nothing after them
		fmt.Fprintf(w, `{"total_count":2,"runner_groups":[%s]}`, pages[r.URL.Query().Get("page")])
	})
	if groups, err := c.Groups(t.Context(), "acme"); err != nil || !slices.Equal(groups, []int64{7, 8}) {
		t.Errorf("it gave the groups %v, and %v; want one of each page", groups, err)
	}
}

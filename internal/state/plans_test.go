// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"maps"
	"regexp"
	"strings"
	"testing"
)

// plans is how SQLite finds the rows of each query that asks for a runner, a scale
// set or a cache volume: what it reads whole, and what it searches, each by its index.
// Few sets and volumes are there, and they may be read whole. The runners never, since
// the history has those of months.
var plans = map[string]string{
	"OpenRunners":         "SCAN runners runners_open",
	"LastJobs":            "SCAN runners runners_of_jobs",
	"CountJobs":           "SCAN runners runners_of_jobs",
	"Runner":              "SEARCH runners rowid",
	"RunnerNamed":         "SEARCH runners sqlite_autoindex_runners_1",
	"TakenResources":      "SCAN runners runners_open",
	"RunnersInImage":      "SCAN runners runners_open",
	"AddRunner":           "SEARCH cache_volumes sqlite_autoindex_cache_volumes_2",
	"SaveRunner":          "",
	"RecordJobsUncounted": "SCAN runners runners_open",
	"RunnersThatStay":     "SCAN runners runners_open",
	"DeleteOldRunners": "SEARCH runners rowid, SEARCH old runners_closed, " +
		"SEARCH cache_volumes sqlite_autoindex_cache_volumes_2",

	"ScaleSets":             "SCAN scale_sets, SEARCH targets rowid",
	"ScaleSet":              "SEARCH scale_sets rowid",
	"WantedScaleSet":        "SEARCH scale_sets scale_sets_wanted",
	"OtherScaleSetAtGitHub": "SEARCH scale_sets scale_sets_at_github",
	"SaveScaleSet":          "",
	"SetLastContact":        "SEARCH scale_sets rowid",
	"SetAssignedJobs":       "SEARCH scale_sets rowid",
	"EndSessionError":       "SEARCH scale_sets rowid",
	"EndRunnerError":        "SEARCH scale_sets rowid",
	// The second search is that of the key, as each set goes.
	"DeleteOldScaleSets":  "SCAN scale_sets, SEARCH runners runners_of_scale_set, SEARCH runners runners_of_scale_set",
	"DeleteUnusedTargets": "SCAN targets, SCAN scale_sets, SCAN cache_volumes, SCAN cache_volumes, SCAN scale_sets",

	"Volumes":        "SCAN cache_volumes, SEARCH targets rowid",
	"Volume":         "SEARCH cache_volumes sqlite_autoindex_cache_volumes_1",
	"VolumeOfRunner": "SEARCH cache_volumes sqlite_autoindex_cache_volumes_2",
	"FreeVolume":     "SEARCH cache_volumes sqlite_autoindex_cache_volumes_2",
	"TakeVolume":     "",
	"ReturnVolume":   "SEARCH cache_volumes sqlite_autoindex_cache_volumes_2",
	"SetVolumeSize":  "SEARCH cache_volumes sqlite_autoindex_cache_volumes_1",
	"RetireVolume":   "SEARCH cache_volumes sqlite_autoindex_cache_volumes_1",
	"DeleteVolume":   "SEARCH cache_volumes sqlite_autoindex_cache_volumes_1",
}

// TestNoQueryReadsTheWholeHistory: beside 90,000 runners that are over, each start of
// one would read them all. A new query says here how SQLite answers it.
func TestNoQueryReadsTheWholeHistory(t *testing.T) {
	s := enter(t, Open, t.TempDir())
	tables, left := regexp.MustCompile(`\b(runners|scale_sets|cache_volumes)\b`), maps.Clone(plans)
	for _, text := range contents(t, "query") {
		for _, part := range strings.Split(text, "-- name: ")[1:] {
			head, query, _ := strings.Cut(part, "\n")
			name, _, _ := strings.Cut(head, " ")
			query, _, _ = strings.Cut(query, ";")
			if !tables.MatchString(query) {
				continue
			}
			want, known := plans[name]
			delete(left, name)
			if have := plan(t, s, query); !known || have != want {
				t.Errorf("%s: SQLite does %q; want %q", name, have, want)
			}
		}
	}
	for name := range left {
		t.Errorf("there is no query %s", name)
	}
}

var (
	argument = regexp.MustCompile(`@\w+`)
	embedded = regexp.MustCompile(`sqlc\.embed\((\w+)\)`)
	step     = regexp.MustCompile(`^(SCAN|SEARCH) \w+|INDEX \w+|INTEGER PRIMARY KEY`)
)

// plan gives what a query reads, one after the other, in the words of plans.
func plan(t *testing.T, s *Store, query string) string {
	t.Helper()
	query = embedded.ReplaceAllString(argument.ReplaceAllString(query, "1"), "$1.*")
	rows, err := s.db.Query("EXPLAIN QUERY PLAN " + query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var reads []string
	for rows.Next() {
		var id, parent, unused int
		var told string
		if err := rows.Scan(&id, &parent, &unused, &told); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(told, "SCAN ") || strings.HasPrefix(told, "SEARCH ") {
			words := strings.Join(step.FindAllString(told, -1), " ")
			reads = append(reads, strings.NewReplacer("INDEX ", "", "INTEGER PRIMARY KEY", "rowid").Replace(words))
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(reads, ", ")
}

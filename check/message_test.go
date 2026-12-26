// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestATextThatWouldBreakItsSignatureIsRefused(t *testing.T) {
	for _, test := range []struct {
		name, title, body string
		lines             string // the ones that are refused
	}{
		{"it has none", "fix: a thing", "What changes.\n\nIt works.", ""},
		{"no description", "fix: a thing", "", ""},
		{"a line begins with it", "fix: a thing", "What changes.\ncommitter of the change", "4"},
		{"it ends a line", "fix: a thing", "It names the committer\nand more", "3"},
		{"it is inside a line, which GitHub breaks anew", "fix: a thing", "It names the committer too.", "3"},
		{"it ends the description", "fix: a thing", "It names the committer", "3"},
		{"the lines end as on Windows", "fix: a thing", "What changes.\r\ncommitter of it\r\n", "4"},
		{"the title has it", "fix: name the committer of a change", "", "1"},
		{"three times", "fix: a thing", "The committer and\n\nthe committer again\ncommitter again", "3 5 6"},
		{"a sign beside it", "fix: a thing", "`committer` begins a header, and so does committer: too.\ncommitters", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			for event, told := range map[string]any{
				"pull_request": map[string]any{"pull_request": map[string]any{"title": test.title, "body": test.body}},
				"merge_group": map[string]any{"merge_group": map[string]any{"head_commit": map[string]any{
					"message": test.title + "\n\n" + test.body}}},
			} {
				text, err := json.Marshal(told)
				if err != nil {
					t.Fatal(err)
				}
				v := messageOf(event, plant(t, map[string]string{"event.json": string(text)}).path("event.json"))
				var lines []string
				for _, one := range shown(v.problems) {
					_, line, _ := strings.Cut(one, ":")
					line, _, _ = strings.Cut(line, ":")
					lines = append(lines, line)
				}
				if got := strings.Join(lines, " "); got != test.lines || v.err != nil || v.read != 1 {
					t.Errorf("%s: it refuses the lines %q, want %q: %+v", event, got, test.lines, v)
				}
			}
		})
	}
}

// A computer has no description to read, and the tree is whole without it. On
// GitHub an event that says nothing is no pass.
func TestWhereThereIsNoTextToJudge(t *testing.T) {
	planted := plant(t, map[string]string{
		"null.json":  `{"pull_request":{"title":"fix: a thing","body":null}}`,
		"empty.json": `{}`,
		"cut.json":   `{"pull_request":`,
	})
	for _, test := range []struct {
		event, file string
		waits       bool
		code        code
	}{
		{"", "", true, holds},
		{"push", "empty.json", true, holds},
		{"schedule", "nowhere.json", true, holds},
		{"pull_request", "null.json", false, holds},
		{"pull_request", "empty.json", false, stopped},
		{"pull_request", "cut.json", false, stopped},
		{"pull_request", "nowhere.json", false, stopped},
		{"merge_group", "null.json", false, stopped},
	} {
		v := messageOf(test.event, planted.path(test.file))
		if v.code() != test.code || (len(v.waits) > 0) != test.waits {
			t.Errorf("%s with %s ends with %d: %+v", test.event, test.file, v.code(), v)
		}
	}
}

func TestTheCheckReadsTheEventOfTheRun(t *testing.T) {
	planted := plant(t, map[string]string{"event.json": `{"pull_request":{"title":"fix: a thing","body":"committer x"}}`})
	t.Setenv("GITHUB_EVENT_NAME", "pull_request")
	t.Setenv("GITHUB_EVENT_PATH", planted.path("event.json"))
	if v := judgeMessage(t.Context(), planted, asked{}); v.code() != broken {
		t.Errorf("ended with %d: %+v", v.code(), v)
	}
}

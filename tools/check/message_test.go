// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import "testing"

// An event of GitHub that has no text is no pass, and a computer has none to read.
func TestATextThatWouldBreakItsSignatureIsRefused(t *testing.T) {
	for _, test := range []struct {
		event, text string
		want        code
	}{
		{"pull_request", `{"pull_request":{"title":"fix: a thing","body":"It has a ` + "`committer`" + ` and committers."}}`, holds},
		{"pull_request", `{"pull_request":{"title":"fix: a thing","body":"It names the committer"}}`, broken},
		{"merge_group", `{"merge_group":{"head_commit":{"message":"fix: a thing\n\ncommitter of it"}}}`, broken},
		{"pull_request", `{}`, stopped},
		{"", "", holds},
	} {
		planted := plant(t, map[string]string{"event.json": test.text})
		t.Setenv("GITHUB_EVENT_NAME", test.event)
		t.Setenv("GITHUB_EVENT_PATH", planted.path("event.json"))
		if v := judged(t, planted, "message"); v.code() != test.want || (len(v.waits) > 0) != (test.event == "") {
			t.Errorf("%s with %s ends with %d: %+v", test.event, test.text, v.code(), v)
		}
	}
}

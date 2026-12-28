// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

import "testing"

// TestOnlyAWholeWordIsGitHubs: one that only begins as GitHub's own is an operator's to use, and is told
// from the ones that look like none of them.
func TestOnlyAWholeWordIsGitHubs(t *testing.T) {
	for word, want := range map[string]struct{ theirs, begins bool }{
		"Ubuntu-24.04":        {true, true},
		"ubuntu-latest-large": {false, true},
		"macos-":              {false, true},
		"my-ubuntu-latest":    {false, false},
	} {
		if theirs, begins := GitHubs(word), LooksLikeGitHubs(word); theirs != want.theirs || begins != want.begins {
			t.Errorf("%q is GitHub's: %t, and begins so: %t", word, theirs, begins)
		}
	}
}

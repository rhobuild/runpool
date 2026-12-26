// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

import "testing"

// TestOnlyAWholeWordIsGitHubs: a word that only begins as GitHub's own is an
// operator's to use, and is told from the ones that look like none of them.
func TestOnlyAWholeWordIsGitHubs(t *testing.T) {
	for _, tc := range []struct {
		words          []string
		theirs, begins bool
	}{
		{[]string{"ubuntu-latest", "Ubuntu-24.04", "ubuntu-slim", "windows-2025", "macos-15", "macOS-latest-xlarge", "xcode-27"}, true, true},
		{[]string{"ubuntu-latest-large", "ubuntu-24", "ubuntu-20.04", "Windows-Builder", "macos-", "xcode-28"}, false, true},
		{[]string{"ubuntu", "my-ubuntu-latest", "linux", "runpool-standard", ""}, false, false},
	} {
		for _, word := range tc.words {
			if got := GitHubs(word); got != tc.theirs {
				t.Errorf("GitHubs(%q) = %t; want %t", word, got, tc.theirs)
			}
			if got := LooksLikeGitHubs(word); got != tc.begins {
				t.Errorf("LooksLikeGitHubs(%q) = %t; want %t", word, got, tc.begins)
			}
		}
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

import (
	"slices"
	"strings"
)

// GitHubs reports whether a word is, whole, a label that GitHub publishes for
// machines of its own. A job that asks for one expects what those machines
// have, and gets one of them also when a set holds the label. GitHub does not
// document that: internal/githubactions/simulator/marks.go has what was seen.
//
// The list is the one of 2026-12-25, of these two pages:
// https://docs.github.com/en/actions/reference/runners/github-hosted-runners
// https://docs.github.com/en/actions/reference/runners/larger-runners
//
// The configuration of 2.0.0 refuses these words. So a label that GitHub
// publishes once that version is out does not enter the list, and is one that
// LooksLikeGitHubs tells: a file that was accepted would be refused.
func GitHubs(word string) bool {
	switch Fold(word) {
	case "ubuntu-latest", "ubuntu-slim",
		"ubuntu-22.04", "ubuntu-22.04-arm",
		"ubuntu-24.04", "ubuntu-24.04-arm",
		"ubuntu-26.04", "ubuntu-26.04-arm",
		"windows-latest", "windows-2022", "windows-2025", "windows-2025-vs2026",
		"windows-11-arm", "windows-11-vs2026-arm",
		"macos-latest", "macos-latest-large", "macos-latest-xlarge",
		"macos-15", "macos-15-intel", "macos-15-large", "macos-15-xlarge",
		"macos-26", "macos-26-intel", "macos-26-large", "macos-26-xlarge",
		"xcode-27", "xcode-27-xlarge":
		return true
	}
	return false
}

// LooksLikeGitHubs reports whether a word begins as those labels do. It may be
// one that GitHub publishes later, one that it took away, or an operator's own.
func LooksLikeGitHubs(word string) bool {
	return slices.ContainsFunc([]string{"ubuntu-", "windows-", "macos-", "xcode-"}, func(begins string) bool {
		return strings.HasPrefix(Fold(word), begins)
	})
}

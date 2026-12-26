// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	labelMatch  = "internal/labels/match.go"
	labelWords  = "internal/labels/words.go"
	labelGitHub = "internal/labels/github.go"
)

func init() { List = append(List, labels...) }

// labels is what would send a job to a machine that it did not ask for, or let
// a profile have a word that promises what it does not give.
var labels = []Fault{
	{
		Name: "a job goes to a profile that has one of its words and not the others",
		File: labelMatch,
		Old: `	for _, word := range asked {
		if !slices.ContainsFunc(s.Labels, func(label string) bool { return Fold(label) == Fold(word) }) {
			return false
		}
	}
	return len(asked) > 0`,
		New: `	return slices.ContainsFunc(asked, func(word string) bool {
		return slices.ContainsFunc(s.Labels, func(label string) bool { return Fold(label) == Fold(word) })
	})`,
		Test: "TestAListGetsWhoeverHoldsEveryWord",
	},
	{
		Name: "a list with no word is said to get every profile",
		File: labelMatch,
		Old:  "	return len(asked) > 0",
		New:  "	return true",
		Test: "TestAnEmptyListGetsNobody",
	},
	{
		Name: "a word in other capitals is another word",
		File: labelWords,
		Old:  "strings.ToLower(word)",
		New:  "word",
		Test: "TestCaseDoesNotMatter",
	},
	{
		Name: "a word with nothing in it is a label",
		File: labelWords,
		Old: `	if word == "" {
		return "is empty"
	}
`,
		Test: "TestWhatMayNotBeAWord/nothing",
	},
	{
		Name: "a label may have any character",
		File: labelWords,
		Old:  `		case !strings.ContainsRune("._-", r):`,
		New:  "		case false:",
		Test: "TestWhatMayNotBeAWord/a_space",
	},
	{
		Name: "a label may begin with a sign",
		File: labelWords,
		Old:  "		case i == 0:",
		New:  "		case i == 0 && r == '-':",
		Test: "TestWhatMayNotBeAWord/a_dot_first",
	},
	{
		Name: "a label has no limit",
		File: labelWords,
		Old:  "	if len(word) > MaxLength {",
		New:  "	if false {",
		Test: "TestWhatMayNotBeAWord/too_long",
	},
	{
		Name: "the longest label that is allowed is refused",
		File: labelWords,
		Old:  "	if len(word) > MaxLength {",
		New:  "	if len(word) >= MaxLength {",
		Test: "TestWhatMayBeAWord",
	},
	{
		Name: "an architecture that the machine does not have is true of it",
		File: labelWords,
		Old:  "	if named != architecture {",
		New:  "	if named == \"\" {",
		Test: "TestAWordOfTheMachineIsTrue",
	},
	{
		Name: "one spelling of an architecture says nothing of the machine",
		File: labelWords,
		Old:  `"x86_64", "x86-64":`,
		New:  `"x86_64":`,
		Test: "TestAWordOfTheMachineIsTrue",
	},
	{
		Name: "a system that no job gets says nothing of the machine",
		File: labelWords,
		Old: `"i686":
		return False`,
		New: `"i686":
		return Unsaid`,
		Test: "TestAWordOfTheMachineIsTrue",
	},
	{
		Name: "a label of an operator is taken for one of GitHub's by how it begins",
		File: labelGitHub,
		Old:  "	return false",
		New:  "	return LooksLikeGitHubs(word)",
		Test: "TestOnlyAWholeWordIsGitHubs",
	},
	{
		Name: "a label that looks like one of GitHub's is not told from the others",
		File: labelGitHub,
		Old:  "strings.HasPrefix(Fold(word), begins)",
		New:  "strings.HasSuffix(Fold(word), begins)",
		Test: "TestOnlyAWholeWordIsGitHubs",
	},
}

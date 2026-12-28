// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

import (
	"strings"
	"testing"
	"unicode"
)

// TestWhatMayBeAWord, and why another text may not. Nothing of the text is in the reason, since it may
// be a secret that stands where a word goes.
func TestWhatMayBeAWord(t *testing.T) {
	long, longProfile := strings.Repeat("a", MaxLength), strings.Repeat("a", MaxProfile)
	for _, tc := range []struct{ word, asLabel, asProfile string }{
		{"Team-a.b_1", "", ""},
		{"09azAZ", "", ""},
		{longProfile, "", ""},
		{longProfile + "a", "", "has more than 40 characters"},
		{long, "", "has more than 40 characters"},
		{long + "a", "has more than 64 characters", "has more than 40 characters"},
		{"", "is empty", "is empty"},
		{"cpu=6", "has a character that is no letter from a to z", "has a character"},
		{"montaña", "has a character that is no letter from a to z", "has a character"},
		{"-large", "begins with '.', '_' or '-'", "begins with"},
	} {
		if got := Fault(tc.word); !strings.HasPrefix(got, tc.asLabel) || (got == "") != (tc.asLabel == "") {
			t.Errorf("as a label %q %q, want %q", tc.word, got, tc.asLabel)
		}
		if got := ProfileFault(tc.word); !strings.HasPrefix(got, tc.asProfile) || (got == "") != (tc.asProfile == "") {
			t.Errorf("as a profile %q %q, want %q", tc.word, got, tc.asProfile)
		}
	}
}

// TestTwoTextsAreOneAsEqualFoldSays, though a letter may have more than two forms.
func TestTwoTextsAreOneAsEqualFoldSays(t *testing.T) {
	for r := range unicode.MaxRune + 1 {
		one, next := string(r), string(unicode.SimpleFold(r))
		if Fold(one) != Fold(next) || !strings.EqualFold(one, Fold(one)) {
			t.Errorf("%q and %q are %q and %q", one, next, Fold(one), Fold(next))
		}
	}
}

// TestAWordOfTheMachineIsTrue or false, in each of its spellings, and any other word says nothing of it.
func TestAWordOfTheMachineIsTrue(t *testing.T) {
	for word, want := range map[string]struct{ amd64, arm64 Truth }{
		"Linux":       {True, True},
		"X64":         {True, False},
		"x86_64":      {True, False},
		"aarch64":     {False, True},
		"macOS":       {False, False},
		"riscv64":     {False, False},
		"cross-arm64": {Unsaid, Unsaid},
	} {
		if amd64, arm64 := About(word, "amd64"), About(word, "arm64"); amd64 != want.amd64 || arm64 != want.arm64 {
			t.Errorf("%q is %q of an amd64 machine and %q of an arm64 one, want %+v", word, amd64, arm64, want)
		}
	}
	if own, other := About("riscv64", "riscv64"), About("x64", "riscv64"); own != True || other != False {
		t.Errorf("of a riscv64 machine riscv64 is %q and x64 is %q", own, other)
	}
}

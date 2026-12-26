// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

import (
	"strings"
	"testing"
)

func TestWhatMayBeAWord(t *testing.T) {
	for _, word := range []string{
		"x", "7", "x64", "x86_64", "ARM64", "Team-A", "a.b-1", "runpool-standard", "ends-with-",
		strings.Repeat("a", MaxLength),
	} {
		if why := Fault(word); why != "" {
			t.Errorf("%q is refused: it %s", word, why)
		}
	}
}

// TestWhatMayNotBeAWord: each reason has its case, and names what is wrong.
func TestWhatMayNotBeAWord(t *testing.T) {
	for name, tc := range map[string]struct{ word, says string }{
		"nothing":              {"", "is empty"},
		"a space":              {"two words", "has ' '"},
		"a comma":              {"java,large", "has ','"},
		"a value":              {"cpu=6", "has '='"},
		"a letter with a sign": {"montaña", "has 'ñ'"},
		"a sign first":         {"-large", "begins with '-'"},
		"a dot first":          {".large", "begins with '.'"},
		"an underscore first":  {"_large", "begins with '_'"},
		"too long":             {strings.Repeat("a", MaxLength+1), "has 65 characters"},
	} {
		t.Run(name, func(t *testing.T) {
			if why := Fault(tc.word); !strings.HasPrefix(why, tc.says) {
				t.Errorf("Fault(%q) = %q; want it to begin with %q", tc.word, why, tc.says)
			}
		})
	}
}

// TestAWordOfTheMachineIsTrue: a system or an architecture is true of the
// machine or it is not, in each of its spellings, and any other word says
// nothing of it.
func TestAWordOfTheMachineIsTrue(t *testing.T) {
	for _, tc := range []struct {
		words        []string
		amd64, arm64 Truth
	}{
		{[]string{"linux", "Linux"}, True, True},
		{[]string{"x64", "X64", "amd64", "x86_64", "x86-64"}, True, False},
		{[]string{"arm64", "ARM64", "aarch64"}, False, True},
		{[]string{"windows", "macos", "macOS", "osx", "darwin", "arm", "x86", "386", "i386", "i686"}, False, False},
		{[]string{"large", "java", "self-hosted", "cross-arm64", "linux-x64", "ubuntu-latest", ""}, Unsaid, Unsaid},
	} {
		for _, word := range tc.words {
			if got := About(word, "amd64"); got != tc.amd64 {
				t.Errorf("%q is %q of an amd64 machine; want %q", word, got, tc.amd64)
			}
			if got := About(word, "arm64"); got != tc.arm64 {
				t.Errorf("%q is %q of an arm64 machine; want %q", word, got, tc.arm64)
			}
		}
	}
}

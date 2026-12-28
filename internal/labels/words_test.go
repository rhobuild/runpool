// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

import (
	"strings"
	"testing"
	"unicode"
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

// TestWhatMayNotBeAWord: each reason has its case. The whole text is compared, since
// nothing of the word may be in it.
func TestWhatMayNotBeAWord(t *testing.T) {
	const (
		character = "has a character that is no letter from a to z, no digit and none of '.', '_' and '-'"
		first     = "begins with '.', '_' or '-', and has to begin with a letter or a digit"
	)
	for name, tc := range map[string]struct{ word, says string }{
		"nothing":              {"", "is empty"},
		"a space":              {"two words", character},
		"a comma":              {"java,large", character},
		"a value":              {"cpu=6", character},
		"a letter with a sign": {"montaña", character},
		"a sign first":         {"-large", first},
		"a dot first":          {".large", first},
		"an underscore first":  {"_large", first},
		"too long":             {strings.Repeat("a", MaxLength+1), "has more than 64 characters"},
		"long, with a space":   {strings.Repeat("a", MaxLength) + " ", character},
	} {
		t.Run(name, func(t *testing.T) {
			if why := Fault(tc.word); why != tc.says {
				t.Errorf("Fault(%q) = %q; want %q", tc.word, why, tc.says)
			}
		})
	}
}

// TestTheNameOfAProfileIsAShorterWord, and is refused with what a word is, but for its length.
func TestTheNameOfAProfileIsAShorterWord(t *testing.T) {
	for name, says := range map[string]string{
		"runpool-standard":                   "",
		strings.Repeat("a", MaxProfile):      "",
		strings.Repeat("a", MaxProfile+1):    "has more than 40 characters, so the name of its scale set may be too long for GitHub: shorten it",
		strings.Repeat("a", MaxLength) + " ": Fault(" "),
		"-large":                             Fault("-large"),
		"":                                   Fault(""),
	} {
		if why := ProfileFault(name); why != says {
			t.Errorf("ProfileFault(%q) = %q; want %q", name, why, says)
		}
	}
}

// TestTwoTextsAreOneAsEqualFoldSays: that is what Go has for two texts that differ by
// their case alone, and Fold gives them one form, which can be a key.
func TestTwoTextsAreOneAsEqualFoldSays(t *testing.T) {
	for r := range unicode.MaxRune + 1 {
		if unicode.SimpleFold(r) == r { // It has one form alone.
			continue
		}
		one, next := string(r), string(unicode.SimpleFold(r))
		if Fold(one) != Fold(next) || !strings.EqualFold(one, Fold(one)) {
			t.Errorf("%q and %q are %q and %q", one, next, Fold(one), Fold(next))
		}
	}
	if got := Fold("Linux ΟΔΌΣ"); got != Fold("LINUX οδός") {
		t.Errorf("a whole name is %q", got)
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
		{[]string{"windows", "win", "win32", "win64", "macos", "macOS", "macosx", "mac", "osx", "darwin", "freebsd", "netbsd", "openbsd"}, False, False},
		{[]string{"arm", "armhf", "armv6", "armv6l", "armv7", "armv7l", "x86", "386", "i386", "i686"}, False, False},
		{[]string{"loong64", "ppc64", "ppc64le", "riscv64", "s390x"}, False, False},
		{[]string{"large", "java", "self-hosted", "cross-arm64", "linux-x64", "ubuntu-latest", "android", "wasm", ""}, Unsaid, Unsaid},
	} {
		for _, word := range tc.words {
			for _, machine := range []struct {
				spellings []string
				want      Truth
			}{{[]string{"amd64", "x64", "x86_64"}, tc.amd64}, {[]string{"arm64", "aarch64"}, tc.arm64}} {
				for _, architecture := range machine.spellings {
					if got := About(word, architecture); got != machine.want {
						t.Errorf("%q is %q of an %s machine; want %q", word, got, architecture, machine.want)
					}
				}
			}
		}
	}
}

// TestAnArchitectureHasOneName, the one that a workflow writes. Another machine
// reads it in the name of a scale set, and it is not the one of runtime.GOARCH.
func TestAnArchitectureHasOneName(t *testing.T) {
	for want, spellings := range map[string][]string{
		"x64":   {"x64", "amd64", "X86_64", "x86-64"},
		"arm64": {"arm64", "ARM64", "aarch64"},
		"":      {"riscv64", "linux", "arm", ""},
	} {
		for _, spelling := range spellings {
			if got := Architecture(spelling); got != want {
				t.Errorf("%q is %q; want %q", spelling, got, want)
			}
		}
	}
	if got := About("x64", "riscv64"); got != False {
		t.Errorf("x64 is %q of a machine of another architecture", got)
	}
}

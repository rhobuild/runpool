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

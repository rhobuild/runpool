// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

import (
	"fmt"
	"strings"
	"unicode"
)

// MaxLength is the longest word, in characters. The number is Runpool's own,
// since GitHub publishes none.
const MaxLength = 64

// MaxWords is how many words one scale set may have, the name of its profile among
// them. The number is Runpool's own, for the same reason.
const MaxWords = 20

// MaxProfile is the longest name of a profile, in characters. GitHub refuses the name of a
// scale set that has more than 64, and publishes no limit. On arm64, 16 of them follow the
// profile, and then come the digits of its number: this leaves 8 for them.
const MaxProfile = 40

// SelfHosted is the word that GitHub gives to every runner that it does not host,
// whoever it is of, but for those of a scale set.
const SelfHosted = "self-hosted"

// Fold gives the form in which two words, or two names of a runner group, are the
// same one for GitHub, which does not look at their case. It is one for all that
// strings.EqualFold takes for equal: a letter may have more than two forms, as σ
// has ς and Σ, and no change to small letters makes them one.
func Fold(word string) string {
	return strings.Map(func(r rune) rune {
		first := r
		for other := unicode.SimpleFold(r); other != r; other = unicode.SimpleFold(other) {
			first = min(first, other)
		}
		if 'A' <= first && first <= 'Z' {
			first += 'a' - 'A'
		}
		return first
	}, word)
}

// Fault says why a text cannot be a word of runs-on here, in a form that goes
// after the text itself. It is empty when it can. It repeats no character of the
// text, which may be a secret that stands where a word goes.
func Fault(word string) string {
	why := misspelt(word)
	if why == "" && len(word) > MaxLength {
		return fmt.Sprintf("has more than %d characters", MaxLength)
	}
	return why
}

// ProfileFault is Fault for the name of a profile, a word that the names of its scale
// sets have to hold whole.
func ProfileFault(name string) string {
	why := misspelt(name)
	if why == "" && len(name) > MaxProfile {
		return fmt.Sprintf("has more than %d characters, so the name of its scale set may be too long for GitHub: shorten it", MaxProfile)
	}
	return why
}

// misspelt is Fault for a word of any length.
func misspelt(word string) string {
	if word == "" {
		return "is empty"
	}
	for i, r := range word {
		switch {
		case 'a' <= r && r <= 'z', 'A' <= r && r <= 'Z', '0' <= r && r <= '9':
		case !strings.ContainsRune("._-", r):
			return "has a character that is no letter from a to z, no digit and none of '.', '_' and '-'"
		case i == 0:
			return "begins with '.', '_' or '-', and has to begin with a letter or a digit"
		}
	}
	return ""
}

// Truth is what a word says of a machine.
type Truth string

const (
	// Unsaid is every other word, also one with such a name inside it: a
	// profile called cross-arm64 may well be of an amd64 machine. What it means
	// is the operator's own matter.
	Unsaid Truth = ""
	True   Truth = "true"
	False  Truth = "false"
)

// X64 and ARM64 are the architectures that a machine of Runpool may have, by the
// names that GitHub has for them.
const (
	X64   = "x64"
	ARM64 = "arm64"
)

// Architecture gives GitHub's name of an architecture from any of its spellings,
// among them the one of runtime.GOARCH. It is empty for every other word.
func Architecture(word string) string {
	switch Fold(word) {
	case "x64", "amd64", "x86_64", "x86-64":
		return X64
	case "arm64", "aarch64":
		return ARM64
	}
	return ""
}

// About says whether a word is true of a machine of Runpool, which has Linux
// and the architecture that is given, in any of its spellings. The words are the
// systems and architectures of the machines that jobs are written for, by the names
// that GitHub, Go and Linux have for them and by their short ones. No android and no
// wasm is among them: a job makes programs for those, and does not run there.
//
// The configuration of 2.0.0 refuses what is false. So no word enters this list,
// nor the one of Architecture, once that version is out: a file that was
// accepted would be refused.
func About(word, architecture string) Truth {
	if Fold(word) == Fold(architecture) { // which may be one that GitHub has no name for
		return True
	}
	switch Fold(word) {
	case "linux":
		return True
	case "windows", "win", "win32", "win64", "macos", "macosx", "mac", "osx", "darwin", "freebsd", "netbsd", "openbsd",
		"arm", "armhf", "armv6", "armv6l", "armv7", "armv7l", "x86", "386", "i386", "i686",
		"loong64", "ppc64", "ppc64le", "riscv64", "s390x":
		return False
	}
	switch named := Architecture(word); named {
	case "":
		return Unsaid
	case Architecture(architecture):
		return True
	}
	return False
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

import (
	"fmt"
	"strings"
)

// MaxLength is the longest word, in characters. The number is Runpool's own,
// since GitHub publishes none.
const MaxLength = 64

// Fold gives the form in which two words are the same one for GitHub, which
// does not look at their case.
func Fold(word string) string { return strings.ToLower(word) }

// Fault says why a text cannot be a word of runs-on here, in a form that goes
// after the text itself. It is empty when it can.
func Fault(word string) string {
	if word == "" {
		return "is empty"
	}
	for i, r := range word {
		switch {
		case 'a' <= r && r <= 'z', 'A' <= r && r <= 'Z', '0' <= r && r <= '9':
		case !strings.ContainsRune("._-", r):
			return fmt.Sprintf("has %q, and only letters from a to z, digits, '.', '_' and '-' may stand in it", r)
		case i == 0:
			return fmt.Sprintf("begins with %q, and has to begin with a letter or a digit", r)
		}
	}
	if len(word) > MaxLength {
		return fmt.Sprintf("has %d characters, and may have %d", len(word), MaxLength)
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
// systems and architectures that GitHub names on an ordinary runner, the names
// that Go has for the same ones, and their other spellings.
//
// The configuration of 2.0.0 refuses what is false. So no word enters this list,
// nor the one of Architecture, once that version is out: a file that was
// accepted would be refused.
func About(word, architecture string) Truth {
	switch Fold(word) {
	case "linux":
		return True
	case "windows", "macos", "osx", "darwin", "arm", "x86", "386", "i386", "i686":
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

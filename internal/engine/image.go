// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"regexp"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

// Image is an image that this machine has.
type Image struct {
	ID           string
	Digest       string   // what its registry calls it; empty when it came from none
	Names        []string // its tags
	Architecture string   // in the words of Go
	User, Folder string   // what the image names for its program
	Variables    []string
	Labels       map[string]string
	Size         int64
}

var pinned = regexp.MustCompile(`^(?:[^@\s]+@)?sha256:[0-9a-f]{64}$`)

// Pinned says whether a name is of the bytes of an image: its ID, or a name with
// a digest. A tag is not, since it may have others tomorrow.
func Pinned(name string) bool { return pinned.MatchString(name) }

// Login is what opens one registry, and it goes to that one alone. What prints
// one shows the registry: the user says whose account it is, so it is hidden too.
type Login struct {
	Registry       string
	User, Password secret.Text
}

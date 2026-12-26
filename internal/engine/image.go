// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"fmt"
	"regexp"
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
// one, or writes it in a log or a document, shows the registry.
type Login struct {
	Registry string
	// fmt asks no method of a field that is not exported, and prints what it
	// finds there: of a function, that is an address.
	reveal func() (user, password string)
}

func NewLogin(registry, user, password string) *Login {
	return &Login{Registry: registry, reveal: func() (string, string) { return user, password }}
}

// Reveal is for the adapter, which sends both.
func (l Login) Reveal() (user, password string) {
	if l.reveal == nil {
		return "", ""
	}
	return l.reveal()
}

// Format is what fmt prints.
func (l Login) Format(state fmt.State, _ rune) { fmt.Fprint(state, l.Registry) }

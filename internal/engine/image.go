// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"fmt"
	"log/slog"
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
// one shows the registry.
type Login struct {
	Registry, User string
	// fmt asks no method of a field that is not exported, and prints what it
	// finds there: of a function, that is an address.
	reveal func() string
}

func NewLogin(registry, user, password string) *Login {
	return &Login{Registry: registry, User: user, reveal: func() string { return password }}
}

// Password is for the adapter, which sends it.
func (l Login) Password() string {
	if l.reveal == nil {
		return ""
	}
	return l.reveal()
}

// Format is what fmt prints, by any verb.
func (l Login) Format(state fmt.State, _ rune) { fmt.Fprint(state, l.Registry) }

// LogValue is what a log writes.
func (l Login) LogValue() slog.Value { return slog.StringValue(l.Registry) }

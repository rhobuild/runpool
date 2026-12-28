// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package secret holds a text that is shown by nothing that prints it. A log, an
// error or a document that has a Text, alone or inside another value, says
// [hidden] in its place, or has an address or nothing where the field is not
// exported. What sends one calls Reveal, and what keeps one keeps a Text, which
// fields_test.go asks of each structure.
package secret

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
)

const hidden = "[hidden]"

// Text is a secret, and its zero value is an empty one. It keeps a function and
// not the text: fmt asks no method of a field that is not exported and prints
// what it finds there, which for a function is an address. So two of them are
// compared by Equal, and neither == nor reflect.DeepEqual serves.
type Text struct{ reveal func() string }

// Hide makes a secret of a text.
func Hide(text string) Text {
	return Text{reveal: func() string { return text }}
}

// Reveal gives the text itself, for whoever sends it to where it is asked for.
func (t Text) Reveal() string {
	if t.reveal == nil {
		return ""
	}
	return t.reveal()
}

// Equal says whether two secrets are the same. The time that it takes tells
// their length alone.
func (t Text) Equal(u Text) bool {
	return subtle.ConstantTimeCompare([]byte(t.Reveal()), []byte(u.Reveal())) == 1
}

// IsZero says whether there is no secret.
func (t Text) IsZero() bool { return t.Reveal() == "" }

// Format is what fmt prints, by any verb.
func (t Text) Format(state fmt.State, _ rune) { fmt.Fprint(state, hidden) }

// String is what a printer that is not fmt asks for.
func (t Text) String() string { return hidden }

// GoString is the same, for one that writes values as Go does.
func (t Text) GoString() string { return t.String() }

// LogValue is what slog writes, whatever its handler is.
func (t Text) LogValue() slog.Value { return slog.StringValue(hidden) }

// MarshalText is what goes to a document, in JSON or in YAML.
func (t Text) MarshalText() ([]byte, error) { return []byte(hidden), nil }

// UnmarshalText hides a secret as it comes in an answer. It refuses what
// MarshalText wrote, since the secret is not there.
func (t *Text) UnmarshalText(text []byte) error {
	if string(text) == hidden {
		return errors.New("the document has the secret hidden")
	}
	*t = Hide(string(text))
	return nil
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package terminal keeps a terminal from obeying a text. Some of what Runpool tells was written by a job,
// which is root in its capsule, or read from a state that is damaged.
package terminal

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Plain quotes as Go does whatever a terminal would obey, the end of a line among it.
func Plain(text string) string {
	var plain strings.Builder
	for len(text) > 0 {
		r, size := utf8.DecodeRuneInString(text)
		one := text[:size]
		if !unicode.IsPrint(r) || r == utf8.RuneError && size == 1 {
			one = strconv.Quote(one)
			one = one[1 : len(one)-1]
		}
		plain.WriteString(one)
		text = text[size:]
	}
	return plain.String()
}

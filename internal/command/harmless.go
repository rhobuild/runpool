// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"io"
	"strconv"
	"unicode"
	"unicode/utf8"
)

// harmless writes for a person, and quotes as Go does whatever a terminal would obey. Some of what a
// command tells was written by a job, which is root in its capsule, or read from a state that is damaged.
type harmless struct{ to io.Writer }

func (h harmless) Write(text []byte) (int, error) {
	var plain []byte
	for left := text; len(left) > 0; {
		r, size := utf8.DecodeRune(left)
		one := string(left[:size])
		if r != '\n' && !unicode.IsPrint(r) || r == utf8.RuneError && size == 1 {
			one = strconv.Quote(one)
			one = one[1 : len(one)-1]
		}
		plain, left = append(plain, one...), left[size:]
	}
	if _, err := h.to.Write(plain); err != nil {
		return 0, err
	}
	return len(text), nil
}

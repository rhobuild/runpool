// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"time"
)

// ErrorInfo is what is wrong with something that the store has, and since when. It
// is no error of Go: a call that keeps one has gone well. The code is for a program,
// which reads no text, and the message is for a person. The store alone gives the
// moment, which stays while the code does.
type ErrorInfo struct {
	Code    string    `json:"code"`
	Message string    `json:"message"`
	Since   time.Time `json:"since"`
}

// Kept is what the state has of a message, which is no more than its beginning when it
// is long. Whoever holds one against that of a row asks for this, or what was cut would be
// another one each time.
func Kept(message string) string { return cut(message) }

// after gives what is wrong its moment: that of the one before when it is the same
// that goes on, and now when it is another.
func (i ErrorInfo) after(before ErrorInfo, now time.Time) (ErrorInfo, error) {
	if i.Code == "" {
		return ErrorInfo{}, errors.New("what is wrong has no code, so nobody could tell it from nothing")
	}
	i.Message, i.Since = Kept(i.Message), now
	if i.Code == before.Code {
		i.Since = before.Since
	}
	return i, nil
}

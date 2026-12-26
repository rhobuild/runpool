// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"time"
)

// Trouble is what goes wrong, and since when. The code is for a program, which
// reads no text, and the text is for a person. The store alone gives the moment,
// which stays while the code does.
type Trouble struct {
	Code  string    `json:"code"`
	Text  string    `json:"text"`
	Since time.Time `json:"since"`
}

// after gives a trouble its moment: that of the one before when it is the same
// that goes on, and now when it is another.
func (t Trouble) after(before Trouble, now time.Time) (Trouble, error) {
	if t.Code == "" {
		return Trouble{}, errors.New("a trouble has no code, so nobody could tell it from none")
	}
	t.Text, t.Since = cut(t.Text), now
	if t.Code == before.Code {
		t.Since = before.Since
	}
	return t, nil
}

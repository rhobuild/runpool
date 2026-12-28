// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// textLimit is what a text about a failure takes at most, in bytes.
const textLimit = 1 << 10

// cut holds a text to its limit, and ends it in a whole character.
func cut(text string) string {
	text = strings.ToValidUTF8(text, "\uFFFD")
	if len(text) <= textLimit {
		return text
	}
	end := textLimit
	for !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end]
}

// stamp and moment write and read a time. The zero one is of what never was.
func stamp(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func moment(stamp int64) time.Time {
	if stamp == 0 {
		return time.Time{}
	}
	return time.UnixMilli(stamp).UTC()
}

// key points at a row of another table by its id, and at none when that is 0.
func key(id int64) sql.NullInt64 { return sql.NullInt64{Int64: id, Valid: id != 0} }

func encode(value any) (string, error) {
	text, err := json.Marshal(value)
	return string(text), err
}

// decode reads the text of a column. An unknown field is refused, since a change
// of the row would take it away without a word. A text that says something else than
// this version writes is damage, which SQLite does not find: to it any text is one.
func decode(column, text string, into any) error {
	if err := json.UnmarshalRead(strings.NewReader(text), into, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("%w (the column %s: %w)", ErrDamaged, column, err)
	}
	return nil
}

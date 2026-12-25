// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package order

import (
	"encoding/json"
	"fmt"
	"io"
)

// The words of a helper. A capsule and a gateway say Ready; the others are a
// capsule's.
const (
	Ready = "ready"
	Lacks = "lacks"
	Busy  = "busy"
)

// NoRunner is the exit code of a capsule in which no runner started.
const NoRunner = 79

// MaxLine is how long one line of a helper may be, with its end.
const MaxLine = 4 << 10

// Word is one line that a helper says on standard output.
type Word struct {
	Word string `json:"word"`
	// Runner is the version of the runner, with Ready.
	Runner string `json:"runner,omitempty"`
	// Names is what the image has not, with Lacks.
	Names []string `json:"names,omitempty"`
}

// Say writes a word as one line.
func Say(out io.Writer, w Word) error {
	line, err := json.Marshal(w)
	if err != nil {
		return err
	}
	if len(line)+1 > MaxLine {
		return fmt.Errorf("the word %q takes %d bytes, and a line has %d", w.Word, len(line)+1, MaxLine)
	}
	_, err = out.Write(append(line, '\n'))
	return err
}

// Hear reads one line that a helper said. Fields that it does not know are
// passed over: an older controller may hear a newer helper.
func Hear(line []byte) (Word, error) {
	if len(line) > MaxLine {
		return Word{}, fmt.Errorf("a line of %d bytes", len(line))
	}
	var w Word
	if err := json.Unmarshal(line, &w); err != nil { //nolint:forbidigo // a newer helper may say more, as the lines above say
		return Word{}, fmt.Errorf("a line that is no word: %w", err)
	}
	if w.Word == "" {
		return Word{}, fmt.Errorf("a line that names no word")
	}
	return w, nil
}

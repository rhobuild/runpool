// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"time"
)

// Kind is which word it is.
type Kind string

// The words of the helper of a capsule. A gateway says Ready and Failed alone.
const (
	// Ready says that the capsule waits for its credential.
	Ready Kind = "ready"
	// Lacks names what the image has not, and Failed says why the capsule could
	// not be prepared. After either one no runner starts.
	Lacks  Kind = "lacks"
	Failed Kind = "failed"
	// Busy says that the runner has a job. It is said again each minute.
	Busy Kind = "busy"
)

const (
	// NoRunner is the exit code of a capsule in which no runner started.
	NoRunner = 79
	// OtherForm is the exit code of a gateway, and of what gives it another policy, when
	// the policy is not of the form that it takes.
	OtherForm = 80
)

// How much is read of what a capsule says: the length of a line with its end,
// and all the lines of a time. A job may write there without end.
const (
	MaxLine  = 4 << 10
	MaxHeard = 64 << 10
	HeardIn  = 10 * time.Minute
)

// Word is one line that a helper says on standard output.
type Word struct {
	Word Kind `json:"word"`
	// Runner is the version of the runner, with Ready.
	Runner string `json:"runner,omitempty"`
	// Policy is the form of a policy that a gateway takes, with Ready.
	Policy int `json:"policy,omitempty"`
	// Names is what the image has not, with Lacks.
	Names []string `json:"names,omitempty"`
	// Why is one sentence, with Failed.
	Why string `json:"why,omitempty"`
}

// Say writes a word as one line. Names and a reason that do not fit in it are
// cut, and say so.
func Say(out io.Writer, w Word) error {
	line, err := w.line()
	if errors.Is(err, errLong) {
		line, err = w.cut().line()
	}
	if err == nil {
		_, err = out.Write(line)
	}
	if err != nil {
		return fmt.Errorf("the word %q: %w", w.Word, err)
	}
	return nil
}

var errLong = fmt.Errorf("it takes more than the %d bytes of a line", MaxLine)

// line is the word as it is written. What counts is its length and not that of
// the text in it, since JSON writes some characters with six bytes.
func (w Word) line() ([]byte, error) {
	line, err := json.Marshal(w)
	if err != nil {
		return nil, err
	}
	if len(line) >= MaxLine {
		return nil, errLong
	}
	return append(line, '\n'), nil
}

// cut leaves of a long word as much as fits: of the names the first ones, and of
// the only text that is left its two ends, since a reason says last what went wrong.
func (w Word) cut() Word {
	// most is the greatest number, up to a limit, with which the word fits.
	most := func(limit int, leave func(int)) {
		leave(sort.Search(limit, func(n int) bool {
			leave(n + 1)
			_, err := w.line()
			return err != nil
		}))
	}
	text := &w.Why
	if names := w.Names; len(names) > 0 {
		most(len(names)-1, func(n int) {
			w.Names = slices.Clone(names[:max(n, 1)])
			if left := len(names) - len(w.Names); left > 0 {
				w.Names = append(w.Names, fmt.Sprintf("and %d more", left))
			}
		})
		text = &w.Names[0]
	}
	if _, err := w.line(); err != nil {
		whole := *text
		most(len(whole)/2, func(n int) {
			*text = strings.ToValidUTF8(whole[:n], "") + " (cut) " + strings.ToValidUTF8(whole[len(whole)-n:], "")
		})
	}
	return w
}

// Hear reads one line that a helper said. A field that it does not know is
// passed over, since a capsule may have a later helper than its controller.
func Hear(line []byte) (Word, error) {
	var w Word
	if err := json.Unmarshal(line, &w); err != nil { //nolint:forbidigo // a later helper may say more, as the lines above say
		return Word{}, fmt.Errorf("a line that is no word: %w", err)
	}
	if w.Word == "" {
		return Word{}, errors.New("a line that names no word")
	}
	return w, nil
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"bytes"
	"fmt"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/order"
)

// How much of a helper's words is read. A job is root in its capsule and may
// write without end on them.
const (
	wordBytes  = 64 << 10
	wordWindow = 10 * time.Minute
)

// ear takes the standard output of a helper as it comes and gives on each
// whole line that is a word. What is over the limits is dropped and told
// once, and never means anything about the job.
type ear struct {
	word func(order.Word)
	tell func(string)

	line    []byte
	skip    bool
	since   time.Time
	read    int
	dropped bool
}

// Write takes some bytes. It always takes them all: a reader that stopped
// would stop the one who writes.
func (e *ear) Write(some []byte) (int, error) {
	total := len(some)
	if e.since.IsZero() || time.Since(e.since) >= wordWindow {
		e.since, e.read, e.dropped = time.Now(), 0, false
	}
	if room := wordBytes - e.read; len(some) > room {
		some = some[:room]
		e.line, e.skip = nil, true // The line that is cut is no line.
		e.drop(fmt.Sprintf("more than %d bytes in %s", wordBytes, wordWindow))
	}
	e.read += len(some)
	for len(some) > 0 {
		piece, rest, whole := bytes.Cut(some, []byte("\n"))
		some = rest
		if !e.skip && len(e.line)+len(piece) >= order.MaxLine {
			e.line, e.skip = nil, true
			e.drop(fmt.Sprintf("a line of more than %d bytes", order.MaxLine))
		}
		if !e.skip {
			e.line = append(e.line, piece...)
		}
		if !whole {
			break
		}
		if !e.skip {
			e.hear(e.line)
		}
		e.line, e.skip = nil, false
	}
	return total, nil
}

func (e *ear) hear(line []byte) {
	word, err := order.Hear(line)
	if err != nil {
		e.drop(err.Error())
		return
	}
	switch word.Word {
	case order.Ready, order.Lacks, order.Busy:
		e.word(word)
	default:
		e.tell(fmt.Sprintf("a word that is not known: %q", word.Word))
	}
}

func (e *ear) drop(why string) {
	if !e.dropped {
		e.dropped = true
		e.tell("dropped: " + why)
	}
}

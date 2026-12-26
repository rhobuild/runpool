// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"time"
)

// Bound is how much of what a container writes is heard. It has no default, and
// one that sets no limit is an error.
type Bound struct {
	Line  int           // bytes of one line, with its end
	Bytes int           // bytes of all the lines that are given in one window
	Every time.Duration // how long a window lasts from its first line; zero is the whole read
}

// Lines gives each whole line of r without its end, until r has no more, and
// says how many bytes it dropped. A line that is too long, that is over what the
// window takes or that has no end is dropped whole, and no part of it is given
// as another line. What each is given is its own only until it returns. Only
// io.EOF itself is the end: an error that has it inside says that a read broke.
func Lines(r io.Reader, b Bound, each func(line []byte)) (dropped int64, err error) {
	if b.Line <= 0 || b.Bytes <= 0 || b.Every < 0 {
		return 0, fmt.Errorf("read what a container writes: the bound %+v is no limit", b)
	}
	lines := bufio.NewReaderSize(r, b.Line)
	var began time.Time
	given, cut := 0, false
	for {
		part, err := lines.ReadSlice('\n')
		if err == nil && !cut && len(part) <= b.Line {
			if b.Every > 0 && time.Since(began) >= b.Every {
				began, given = time.Now(), 0
			}
			if given+len(part) <= b.Bytes {
				given += len(part)
				each(bytes.TrimSuffix(part, []byte("\n")))
				continue
			}
		}
		dropped += int64(len(part))
		cut = len(part) == lines.Size() && errors.Is(err, bufio.ErrBufferFull) // and not an error of r with that name
		switch {
		case err == nil, cut:
		case err == io.EOF:
			return dropped, nil
		default:
			return dropped, fmt.Errorf("read what a container writes: %w", err)
		}
	}
}

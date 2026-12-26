// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"bytes"
	"context"
	"io"
	"sync"
	"time"
)

// stream is what one side writes and others read, now or later: the output of a
// container, or its input. It keeps whole lines, each with the time of its end.
type stream struct {
	mu   sync.Mutex
	last *sheet
	most int64  // the size of a sheet, or zero for one that takes all
	open []byte // a line that has no end yet
	over bool
	more chan struct{} // closed, and made again, when something changes
}

// sheet is what a stream keeps, as the file of a log does. When it is full the
// next line begins another one. Whoever reads it goes on to that one, and whoever
// comes later never sees what it had.
type sheet struct {
	first int // the number of its first line in the whole stream
	lines []line
	size  int64
	next  *sheet
}

func (s *sheet) end() int { return s.first + len(s.lines) }

type line struct {
	at   time.Time
	text []byte // empty when it went aside
}

func newStream(most int64) *stream {
	return &stream{last: new(sheet), most: most, more: make(chan struct{})}
}

func (s *stream) tell() {
	close(s.more)
	s.more = make(chan struct{})
}

func (s *stream) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.over {
		return 0, io.ErrClosedPipe
	}
	s.open = append(s.open, p...)
	for {
		end := bytes.IndexByte(s.open, '\n') + 1
		if end == 0 {
			return len(p), nil
		}
		s.keep(s.open[:end], end)
		s.open = s.open[end:]
	}
}

func (s *stream) keep(text []byte, size int) {
	if s.most > 0 && s.last.size >= s.most {
		s.last.next = &sheet{first: s.last.end()}
		s.last = s.last.next
	}
	s.last.lines = append(s.last.lines, line{time.Now(), text})
	s.last.size += int64(size)
	s.tell()
}

// aside is the standard error of a container. No reader hears it, and it takes
// room beside what they hear.
type aside struct{ *stream }

func (a aside) Write(p []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.over {
		return 0, io.ErrClosedPipe
	}
	a.keep(nil, len(p))
	return len(p), nil
}

// end lets nobody write any more.
func (s *stream) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.over {
		return
	}
	if len(s.open) > 0 {
		s.keep(s.open, len(s.open))
	}
	s.over = true
	s.tell()
}

// reader is one who reads a stream from a moment on. When his context ends he
// still gets what there was by then, and no more.
type reader struct {
	ctx   context.Context
	of    *stream
	on    *sheet
	since time.Time
	next  int // the number of the line that he reads next
	until int // the one that he does not read, once his context has ended
	rest  []byte
}

func (s *stream) from(ctx context.Context, since time.Time) *reader {
	s.mu.Lock()
	defer s.mu.Unlock()
	return &reader{ctx: ctx, of: s, on: s.last, since: since, next: s.last.first, until: -1}
}

func (r *reader) Read(p []byte) (int, error) {
	for len(r.rest) == 0 {
		r.of.mu.Lock()
		if r.until < 0 && r.ctx.Err() != nil {
			r.until = r.of.last.end()
		}
		on, over, more := *r.on, r.of.over, r.of.more
		r.of.mu.Unlock()
		switch {
		case r.next == r.until:
			return 0, context.Cause(r.ctx)
		case r.next < on.end():
			if one := on.lines[r.next-on.first]; !one.at.Before(r.since) {
				r.rest = one.text
			}
			r.next++
		case on.next != nil:
			r.on = on.next
		case over:
			return 0, io.EOF
		default:
			select {
			case <-more:
			case <-r.ctx.Done():
				return 0, context.Cause(r.ctx)
			}
		}
	}
	n := copy(p, r.rest)
	r.rest = r.rest[n:]
	return n, nil
}

// drip is an answer with no end: a line each second.
type drip struct{ ctx context.Context }

func (d drip) Read(p []byte) (int, error) {
	select {
	case <-time.After(time.Second):
		return copy(p, "and more\n"), nil
	case <-d.ctx.Done():
		return 0, context.Cause(d.ctx)
	}
}

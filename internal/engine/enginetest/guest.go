// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"time"
)

// GuestPath is where an image of the suite has Guest.
const GuestPath = "/guest"

// spoken is the code of a guest that said its words, so that it is told from one
// that no engine started.
const spoken = 3

// ready is the first line of a guest that waits for something, working is what one says
// while it goes on, and unheard is one that it writes where Output does not read.
const (
	ready   = "ready"
	working = "working"
	unheard = "an error of the guest"
)

// Guest is the program in the containers of the suite. Its first argument says
// what it does.
func Guest(ctx context.Context, p Process) (code int) {
	if len(p.Arguments) == 0 {
		return 2
	}
	rest, err := p.Arguments[1:], error(nil)
	switch p.Arguments[0] {
	case "says": // each word in a line of its own
		fmt.Fprintln(p.Errors, unheard)
		fmt.Fprintln(p.Out, strings.Join(rest, "\n"))
		return spoken
	case "repeats": // what it is given, until there is no more
		fmt.Fprintln(p.Out, ready)
		_, err = io.Copy(p.Out, p.In)
	case "reads":
		var text []byte
		if text, err = fs.ReadFile(p.Files, rest[0]); err == nil {
			_, err = p.Out.Write(text)
		}
	case "floods":
		for range floodLines {
			fmt.Fprintln(p.Out, floodLine)
		}
	case "rests":
		<-time.After(10 * time.Millisecond)
	case "waits":
		fmt.Fprintln(p.Out, ready)
		select {
		case <-p.Stop:
		case <-ctx.Done():
		}
	case GuestCheck:
		<-time.After(time.Second) // it is there long enough to be seen
	case "watches":
		fmt.Fprintln(p.Out, ready)
		var found bool
		if found, err = watch(ctx, p.Files, p.Stop); found {
			return spoken
		}
	case "refuses to end":
		fmt.Fprintln(p.Out, ready)
		<-ctx.Done()
	case "goes on": // until its container is ended, and says so where that one writes
		for err == nil && ctx.Err() == nil {
			_, err = fmt.Fprintln(p.Container, working)
			<-time.After(10 * time.Millisecond)
		}
	default:
		err = fmt.Errorf("%q is nothing that it does", p.Arguments[0])
	}
	if err != nil {
		fmt.Fprintln(p.Errors, err)
		return 1
	}
	return 0
}

const (
	floodLines = 5_000
	floodLine  = "more and more"
)

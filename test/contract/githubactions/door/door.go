// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package door is the one way out of a suite whose log anybody may read. The suite runs in a
// program of its own, and all that it writes goes through the one that started it, which hides
// there what is private. So no test has to hide what it says, and none can forget to.
//
// It takes a second program because the first one does not write all by itself: the runtime
// tells of a panic on the standard error of the process, past any os.Stderr that a test sees,
// and testing panics with the text of a line that came after its test.
package door

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"
)

// Mark is the variable that a program has behind the door.
const Mark = "RUNPOOL_BEHIND_THE_DOOR"

// Behind says whether this program was started by Open.
func Behind() bool { return os.Getenv(Mark) != "" }

// Open starts this same program again, with its arguments and its environment, and gives the
// code with which it ends. One that something else ended is an error. Each line that it writes
// goes to out once it is whole and hide has changed it.
func Open(ctx context.Context, out io.Writer, hide func(string) string) (int, error) {
	self, err := os.Executable()
	if err != nil {
		return 0, err
	}
	suite := exec.CommandContext(ctx, self, os.Args[1:]...)
	// The page of the run is another way out, which only the program that reads the log needs.
	suite.Env = append(os.Environ(), Mark+"=yes", "GITHUB_STEP_SUMMARY=")
	suite.WaitDelay = 10 * time.Second // for a program that the suite left with its output
	through := &lines{out: out, hide: hide}
	suite.Stdout, suite.Stderr = through, through // one writer, so the order stays
	err = suite.Run()
	code := 0
	if ended, ok := errors.AsType[*exec.ExitError](err); ok && ended.Exited() {
		code, err = ended.ExitCode(), nil
	}
	return code, errors.Join(err, through.end())
}

// lines passes on each line once it is whole, since a name may come in two pieces.
type lines struct {
	out  io.Writer
	hide func(string) string
	part []byte // a line whose end has not come
}

func (l *lines) Write(piece []byte) (int, error) {
	l.part = append(l.part, piece...)
	for {
		line, rest, whole := bytes.Cut(l.part, []byte("\n"))
		if !whole {
			return len(piece), nil
		}
		if err := l.pass(line, "\n"); err != nil {
			return 0, err
		}
		l.part = rest
	}
}

// end passes on what came after the last end of a line.
func (l *lines) end() error {
	err := l.pass(l.part, "")
	l.part = nil
	return err
}

// pass writes a line as anybody may read it.
func (l *lines) pass(line []byte, end string) error {
	_, err := io.WriteString(l.out, l.hide(string(line))+end)
	return err
}

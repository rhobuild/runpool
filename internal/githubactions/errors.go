// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// What a call to GitHub fails with is one of these, for errors.Is. The one
// exception is a call whose context ended, which gives the error of the context.
var (
	// ErrSessionConflict is the answer to an opening while another session has
	// the scale set. After a crash that is the one of the dead controller, which
	// GitHub keeps until it expires by inactivity, so its successor waits and
	// asks again. The lock of the state admits one controller, so none is alive.
	ErrSessionConflict = errors.New("another session has the scale set")
	// ErrSessionLost: nothing more comes by this session, and another one has to
	// be opened.
	ErrSessionLost = errors.New("the session serves no more")
	// ErrRunnerNotFound: the registration is already gone, which is what a
	// cleanup wanted.
	ErrRunnerNotFound = errors.New("there is no such runner")
	// ErrRunnerExists: a runner has that name already.
	ErrRunnerExists = errors.New("there is a runner of that name")
	// ErrJobStillRunning: GitHub takes the runner for busy and does not remove
	// it, so the registration outlives the capsule.
	ErrJobStillRunning = errors.New("the runner still has a job")
	// ErrSetExists: a scale set has that name already.
	ErrSetExists = errors.New("there is a scale set of that name")
	// ErrLabelsDropped: a scale set was made with other labels than those that were
	// asked for, as by a GitHub Enterprise Server that takes one alone.
	ErrLabelsDropped = errors.New("the server gave it other labels")
	// ErrNoGroup: the target has no runner group of that name.
	ErrNoGroup = errors.New("there is no such runner group")
	// ErrNotFound is any other thing that is not there: the scale set, or the
	// target itself for this credential.
	ErrNotFound = errors.New("it is not there")
	// ErrRefused: the credential does not serve for what was asked.
	ErrRefused = errors.New("the credential is refused")
	// ErrLimited: GitHub asks to wait, for as long as Error.RetryAfter when it
	// says how long.
	ErrLimited = errors.New("GitHub asks to wait")
	// ErrFailed is any other answer that is no success.
	ErrFailed = errors.New("it failed")
	// ErrNoAnswer: GitHub was not reached, or its answer did not arrive whole in
	// the time of the call. What was asked may have been done.
	ErrNoAnswer = errors.New("no answer came")
	// ErrMalformed: the answer says that it was done, and lacks what it is for or
	// is too long to be read.
	ErrMalformed = errors.New("the answer is not usable")
	// ErrBroken: the client below panicked. What was asked may have been done.
	ErrBroken = errors.New("the client of GitHub broke")
)

// Error is a call to GitHub that failed. It holds no error of the client below,
// so nobody comes to depend on one.
type Error struct {
	// Op is what was tried, such as "open a session".
	Op string
	// Status is that of the answer, or zero when none came.
	Status int
	// Exception is GitHub's own name of the refusal, when it gives one.
	Exception string
	// Words are the first ones of GitHub, or of the network when no answer
	// came: one line of at most 200 bytes, with no URL.
	Words string
	// RetryAfter is how long GitHub asks to wait, or zero.
	RetryAfter time.Duration
	// Request is GitHub's id of the call, for its support. The log has it, and the
	// text does not, or the same failure would read as a new one each time.
	Request string

	kind error
	// message is what serves of a message that could not be read, for Poll.
	message Update
}

// Unwrap gives which of the errors above it is.
func (e *Error) Unwrap() error { return e.kind }

func (e *Error) Error() string {
	text := e.Op
	if e.kind != nil {
		text += ": " + e.kind.Error()
	}
	if e.Status != 0 {
		text += ": " + strings.TrimSpace(strconv.Itoa(e.Status)+" "+http.StatusText(e.Status))
	}
	if e.Exception != "" {
		text += ", " + e.Exception
	}
	if e.Words != "" {
		text += ": " + e.Words
	}
	return text
}

// LogValue is the text and the id of the call.
func (e *Error) LogValue() slog.Value {
	if e.Request == "" {
		return slog.StringValue(e.Error())
	}
	return slog.StringValue(e.Error() + " (request " + e.Request + ")")
}

const wordsLimit = 200

var (
	// located is a whole URL, or what has the query of one. The marks of both may
	// be escaped, as another URL, JSON or HTML does it.
	located = regexp.MustCompile(`(?i)[^\s"'<>]*((:|%3a)(\\?/|%2f|&#x2f;){2}|\?|%3f)[^\s"'<>]+`)
	// passing is what is new each time that the same thing fails: the hour, the
	// port that this computer gave to a connection, and the number of a request in
	// one of HTTP/2.
	passing = regexp.MustCompile(`\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d\S*|\S+:\d+->|stream ID \d+; |LastStreamID=\d+, `)
)

// words makes of a text what an Error may say of it. The id is the one of the
// call, which GitHub repeats in some of its texts.
func words(text, id string) string {
	text = passing.ReplaceAllString(located.ReplaceAllString(text, "[address]"), "")
	if id != "" {
		text = strings.ReplaceAll(text, id, "")
	}
	text = strings.Join(strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsGraphic(r) || unicode.IsSpace(r) }), " ")
	return strings.ToValidUTF8(text[:min(len(text), wordsLimit)], "")
}

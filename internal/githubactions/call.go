// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/actions/scaleset"
)

// The limits of a call. GitHub holds a poll that has nothing to tell for 50 seconds.
const (
	callLimit = 30 * time.Second // what fails at once is asked again for 23 at most
	pollLimit = 90 * time.Second
	// twoPollsLimit is for a poll that is asked again. A connection that died after
	// its first ping ends one 70 seconds after it began, and then the other may be
	// held for its 50.
	twoPollsLimit = 140 * time.Second
)

// way is how a call is made.
type way struct {
	// limit is for the whole call, with all that it asks again.
	limit time.Duration
	// once is the method of the requests that are sent once, or empty. One that
	// failed may have been done, and what creates would then create twice.
	once string
}

var (
	repeating = way{limit: callLimit}
	creating  = way{limit: callLimit, once: http.MethodPost}
	// polling asks once, since who polls asks again by himself.
	polling = way{limit: pollLimit, once: http.MethodGet}
)

// call is one use of the client, which may send several requests. The transport
// finds it in the context and writes what came of each.
type call struct {
	how     way
	last    *answer // nil before the first request
	spent   bool    // the last request is one that is sent once
	renewed bool    // its session got a new token
}

type callKey struct{}

// lastOf gives the answer to the last request of a call, or nil when it made none. It
// is for the function that is given to ask.
func lastOf(ctx context.Context) *answer { return ctx.Value(callKey{}).(*call).last }

// lacking is what an answer has to have and has not. It is told by the function
// that is given to ask.
type lacking string

func (l lacking) Error() string { return "it has no " + string(l) }

// ask uses the client once, for a limited time, and makes of its error one of ours.
// That error is made from what the transport saw. What the client says of it is read
// for one thing, whether it is a limit of GitHub, since the client knows each form of
// one.
func ask[T any](ctx context.Context, op string, how way, do func(context.Context) (T, error)) (got T, err error) {
	var none T
	c := &call{how: how}
	within, end := context.WithTimeout(ctx, how.limit)
	defer end()
	defer func() {
		// A panic of the client ends its call, and not the program.
		if fault := recover(); fault != nil {
			got, err = none, c.broke(op, fault)
		}
	}()
	got, err = do(scaleset.WithRequestRetry(context.WithValue(within, callKey{}, c), c.repetition))
	if err == nil {
		return got, nil
	}
	if ended := ctx.Err(); ended != nil {
		return none, fmt.Errorf("%s: %w", op, ended)
	}
	if within.Err() != nil {
		c.late()
	}
	return none, c.failed(op, err)
}

// tell is ask for what gives nothing back.
func tell(ctx context.Context, op string, do func(context.Context) error) error {
	_, err := ask(ctx, op, repeating, func(ctx context.Context) (struct{}, error) { return struct{}{}, do(ctx) })
	return err
}

// repetition has the client ask again as it does by itself, but for what is sent
// once. Its own rule for a limit is named here, since with none it asks again for the
// token of the service before the time that GitHub gave.
func (c *call) repetition(r *scaleset.RetryConfig) {
	r.ShouldRetry = func(ctx context.Context, resp *http.Response, err error) (bool, error) {
		if c.spent {
			return false, nil
		}
		return scaleset.DefaultShouldRetry(ctx, resp, err)
	}
	r.OnRateLimit = func(ctx context.Context, limit *scaleset.RateLimitError) (time.Duration, bool) {
		if c.spent {
			return 0, false
		}
		return scaleset.DefaultOnRateLimit(ctx, limit)
	}
}

// late writes that the limit ended the call. What it waited for may have been no
// request of its own but the token that another call was asking for, and then what
// GitHub said last is not why it failed.
func (c *call) late() {
	if c.last == nil || c.last.broken == nil {
		c.last = &answer{}
	}
	if !c.last.came() {
		c.last.broken = fmt.Errorf("it took more than %s", c.how.limit)
	}
}

func (c *call) broke(op string, fault any) *Error {
	e := &Error{Op: op, Words: words(fmt.Sprint(fault), ""), kind: ErrBroken}
	if c.last != nil {
		e.Status, e.Request = c.last.status, c.last.request
		e.message, _ = c.last.message()
	}
	return e
}

func (c *call) failed(op string, err error) *Error {
	last := c.last
	if last == nil {
		// Nothing was asked: an address that GitHub gave before is none.
		return &Error{Op: op, Words: "it gave an address that is none", kind: ErrMalformed}
	}
	exception, text := last.refusal()
	limit, limited := errors.AsType[*scaleset.RateLimitError](err)
	message, of := last.message()
	e := &Error{Op: op, Request: last.request, kind: kindOf(c, limited, exception), message: message}
	switch lacks, ours := errors.AsType[lacking](err); {
	case !last.came():
		e.Words = words(last.broken.Error(), "")
		return e
	case ours:
		text = lacks.Error()
	case last.good() && last.broken != nil:
		text = "it is too long"
	case of != "":
		text = "its content cannot be read, and its type is " + of
	case message.ID != 0:
		text = "its content cannot be read, and it has no type"
	case last.good() && last.place == queue:
		text = "its content cannot be read, and it has no id"
	}
	e.Status, e.Exception, e.Words = last.status, words(exception, ""), words(text, last.request)
	e.RetryAfter = last.pause
	if limited {
		e.RetryAfter = max(e.RetryAfter, limit.RetryAfter)
	}
	return e
}

// kindOf gives the one kind of a failure, which is the first that fits. The client
// looks for AgentNotFoundException inside the name of a refusal, and the source of
// actions/runner has TaskAgentNotFoundException, so such a name is read by its end.
func kindOf(c *call, limited bool, exception string) error {
	last := c.last
	switch {
	case !last.came():
		return ErrNoAnswer
	case limited:
		return ErrLimited
	case strings.HasSuffix(exception, "AgentExistsException"):
		return ErrRunnerExists
	case strings.HasSuffix(exception, "AgentNotFoundException"):
		return ErrRunnerNotFound
	case strings.HasSuffix(exception, "JobStillRunningException"):
		return ErrJobStillRunning
	case exception == "RunnerScaleSetExistsException":
		return ErrSetExists
	case last.status == http.StatusConflict && last.place == opening:
		return ErrSessionConflict
	case exception == "RunnerScaleSetSessionExpiredException",
		last.status == http.StatusNotFound && last.place == session,
		// The client renews a session once. A token that is refused right
		// after does not get better.
		last.status == http.StatusUnauthorized && last.place != exchange && c.renewed:
		return ErrSessionLost
	case last.good() && last.place == groups && last.counts(0):
		return ErrNoGroup
	case last.status == http.StatusNotFound:
		return ErrNotFound
	case last.status == http.StatusUnauthorized, last.status == http.StatusForbidden:
		return ErrRefused
	case last.good():
		return ErrMalformed
	default:
		return ErrFailed
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/actions/scaleset"
)

// call is one use of the client, which may send several requests. The transport
// finds it in the context and writes what came of each.
type call struct {
	last    *answer // nil before the first request
	renewed bool    // its session got a new token
}

type callKey struct{}

// lacking is what an answer has to have and has not. It is told by the function
// that is given to ask.
type lacking string

func (l lacking) Error() string { return "it has no " + string(l) }

// ask uses the client once, and makes of its error one of ours. That error is
// made from what the transport saw. What the client says of it is read for one
// thing, whether it is a limit of GitHub, since the client knows each form of one.
func ask[T any](ctx context.Context, op string, do func(context.Context) (T, error)) (T, error) {
	c := &call{}
	got, err := do(context.WithValue(ctx, callKey{}, c))
	if err == nil {
		return got, nil
	}
	var none T
	if ended := ctx.Err(); ended != nil {
		return none, fmt.Errorf("%s: %w", op, ended)
	}
	return none, c.failed(op, err)
}

// tell is ask for what gives nothing back.
func tell(ctx context.Context, op string, do func(context.Context) error) error {
	_, err := ask(ctx, op, func(ctx context.Context) (struct{}, error) { return struct{}{}, do(ctx) })
	return err
}

func (c *call) failed(op string, err error) *Error {
	last := c.last
	if last == nil {
		// Nothing was asked: an address that GitHub gave before is none.
		return &Error{Op: op, Words: "it gave an address that is none", kind: ErrMalformed}
	}
	exception, text := last.refusal()
	limit, limited := errors.AsType[*scaleset.RateLimitError](err)
	e := &Error{Op: op, Request: last.request, kind: kindOf(c, limited, exception)}
	switch lacks, ours := errors.AsType[lacking](err); {
	case !last.came():
		e.Words = words(last.broken.Error(), "")
		return e
	case ours:
		text = lacks.Error()
	case last.good() && last.broken != nil:
		text = "it is too long"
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
	case last.good() && last.place == groups && last.empty():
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

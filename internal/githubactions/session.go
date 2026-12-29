// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"context"
	"errors"
	"fmt"

	"github.com/actions/scaleset"
)

// Session is the one session of a scale set. GitHub gives the set jobs up to the number that
// the last poll announced, and tells of them in the messages. The client below renews the
// session by itself.
type Session struct {
	mc       *scaleset.MessageSessionClient
	assigned int
	last     int // the message that was handled last, after which the next poll asks
}

// OpenSession opens the one session that a scale set may have. One that lacks what it
// needs is closed again, or it would keep the set from the next one.
func (c *Client) OpenSession(ctx context.Context, scaleSetID int, owner string) (*Session, error) {
	mc, err := ask(ctx, "open a session", creating, func(ctx context.Context) (*scaleset.MessageSessionClient, error) {
		mc, err := c.c.MessageSessionClient(ctx, scaleSetID, owner)
		if err != nil {
			return nil, err
		}
		return mc, lackOf(mc.Session())
	})
	if err == nil {
		return &Session{mc: mc, assigned: mc.Session().Statistics.TotalAssignedJobs}, nil
	}
	if e, ours := errors.AsType[*Error](err); ours && mc != nil && mc.Session().SessionID != noID {
		if left := tell(ctx, "close it", mc.Close); left != nil {
			e.Words = words(e.Words+"; "+left.Error(), "")
			if limit, ours := errors.AsType[*Error](left); ours {
				e.RetryAfter = limit.RetryAfter
			}
		}
	}
	return nil, err
}

// noID is the id of a session that has none.
var noID = scaleset.RunnerScaleSetSession{}.SessionID

// lackOf says what a session needs and has not. The client takes one whatever it lacks.
func lackOf(s scaleset.RunnerScaleSetSession) error {
	switch {
	case s.SessionID == noID:
		return lacking("id")
	case s.MessageQueueURL == "":
		return lacking("address")
	case s.MessageQueueAccessToken == "":
		return lacking("token")
	case s.Statistics == nil:
		return lacking("statistics")
	default:
		return nil
	}
}

// Assigned is how many jobs GitHub said that the scale set had when the session was
// opened. After a restart these are the ones to serve first. Later numbers come with
// the messages: what a renewal says is not read.
func (s *Session) Assigned() int { return s.assigned }

// next waits for one message, or for none. What was seen of it has its number, when it
// has one.
func (s *Session) next(ctx context.Context, room int) (msg *scaleset.RunnerScaleSetMessage, seen Update, err error) {
	type brought struct {
		msg  *scaleset.RunnerScaleSetMessage
		seen Update
	}
	last := s.last // the client below may outlive the call
	got, err := ask(ctx, "wait for a message", polling, func(ctx context.Context) (brought, error) {
		msg, err := s.mc.GetMessage(ctx, last, room)
		if err != nil || msg == nil {
			return brought{}, err
		}
		if msg.MessageID < 1 {
			return brought{}, lacking("id") // by which GitHub is told to forget it
		}
		seen, _ := lastOf(ctx).message()
		return brought{msg, seen}, nil
	})
	return got.msg, got.seen, s.failed(err)
}

// failed gives the error of a call of the session. The client puts what a renewal
// brought in the place of the session, whatever it lacks, and with no address or no
// token nothing more is heard. The error keeps what GitHub answered to the call.
func (s *Session) failed(err error) error {
	e, ours := errors.AsType[*Error](err)
	switch now := s.mc.Session(); {
	case !ours:
		return err
	case now.MessageQueueURL == "":
		e.kind, e.Words = ErrSessionLost, "its renewal gave no address"
	case now.MessageQueueAccessToken == "":
		e.kind, e.Words = ErrSessionLost, "its renewal gave no token"
	}
	return e
}

// acquire takes jobs that a message offered.
func (s *Session) acquire(ctx context.Context, ids []int64) error {
	_, err := ask(ctx, fmt.Sprintf("acquire %d offered jobs", len(ids)), creating, func(ctx context.Context) ([]int64, error) {
		return s.mc.AcquireJobs(ctx, ids)
	})
	return s.failed(err)
}

// Handled tells GitHub to forget a message, and from then on the polls ask for what
// comes after it. That stands when GitHub refuses, since the message was handled here.
func (s *Session) Handled(ctx context.Context, id int64) error {
	s.last = int(id)
	return s.failed(tell(ctx, "acknowledge a message", func(ctx context.Context) error {
		return s.mc.DeleteMessage(ctx, int(id))
	}))
}

func (s *Session) Close(ctx context.Context) error { return tell(ctx, "close the session", s.mc.Close) }

// Leave ends the session of a scale set to which nobody listens until another one opens. It
// announces zero first, or GitHub would go on giving the set jobs up to its last number. The
// session is closed whatever became of that. A message that comes meanwhile is not
// acknowledged, so the next session has it.
//
// With no error GitHub closed the session, and the zero was sent to it and not refused.
// Nothing says that it took the number, since it holds a poll that has nothing to tell.
func (s *Session) Leave(ctx context.Context) error {
	last := s.last
	told, untold := ask(ctx, "announce zero", leaving, func(ctx context.Context) (bool, error) {
		_, err := s.mc.GetMessage(ctx, last, 0)
		return lastOf(ctx).announced(), err
	})
	if _, err := ask(ctx, "close the session", closing, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, s.mc.Close(ctx)
	}); err != nil {
		return err
	}
	if told {
		return nil
	}
	return s.failed(untold)
}

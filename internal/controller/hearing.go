// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"time"

	"github.com/rhobuild/runpool/v2/internal/controller/listen"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// hearing is somebody who listens to one scale set of GitHub, by one credential at one address.
type hearing struct {
	name     string
	githubID int
	by       asker
	// open says that he has a session, or had one as he was told to go. This and the next one are of
	// whoever has the lock of the servings.
	open    bool
	stopped bool
	stop    chan struct{}
	over    chan struct{} // is closed when he has gone, and then
	failed  error         // says why GitHub may still have his session, or the last number of the set
}

// leave has him go. The lock is held.
func (h *hearing) leave() {
	if !h.stopped {
		h.stopped = true
		close(h.stop)
	}
}

// hear listens to a set until it is told to leave. Then the set gets whom it needs next, if it does.
func (s *servings) hear(one *serving, h *hearing) {
	id, messages := one.id, Messages{s.Book.Store}
	pulse := s.Beats.begins(state.LoopSessions, "the scale set "+h.name)
	defer pulse.ends()
	loop := listen.Loop{
		Open:  func(ctx context.Context, _ error) (listen.Session, error) { return s.open(ctx, h) },
		Room:  func() (int, <-chan struct{}) { return s.Pool.Room(id) },
		Taken: func(assigned int, opening bool) { s.Pool.Heard(id, assigned, opening) },
		Keep:  func(ctx context.Context, u githubactions.Update) error { return messages.Keep(ctx, id, u) },
		Beat: func(ctx context.Context, p listen.Pass) {
			err := messages.Beat(ctx, id, p)
			if p.Heard || p.Failed != nil {
				s.tells(&s.contacts, "how the sessions go", err)
			}
			s.Pool.Session(id, p.Open)
			s.mu.Lock()
			defer s.mu.Unlock()
			if !h.stopped { // The last sign says that there is no session, before it is closed.
				h.open = p.Open
			}
			s.adjust(one)
			pulse.passed(err) // What fails in his session is in the row of the set.
		},
		Log: s.Log.With("scaleSet", h.name),
	}
	err := loop.Run(s.inside, h.stop)
	if err != nil && s.inside.Err() != nil {
		err = context.Cause(s.inside)
	}
	s.mu.Lock()
	h.failed, one.hearing = err, nil
	close(h.over)
	s.adjust(one)
	// With no session the listener has said why, and in a stop Leave does.
	unsaid := h.open && !s.left && s.inside.Err() == nil
	s.mu.Unlock()
	if unsaid {
		s.unleft(h)
	}
}

// unleft logs why a set was not left in order, once nobody listens to it any more.
func (s *servings) unleft(h *hearing) {
	if h.failed != nil {
		s.Log.Warn("a scale set was not left in order, and GitHub may go on giving it jobs", "scaleSet", h.name, "error", h.failed)
	}
}

// open opens a session. While GitHub asks his credential to wait it is not asked, whoever was told so.
func (s *servings) open(ctx context.Context, h *hearing) (listen.Session, error) {
	if rests := time.Until(s.Accounts.Hold(h.by.credential).Until()); rests > 0 {
		return nil, &githubactions.Error{Op: "open a session", Words: "GitHub asked this credential to wait", RetryAfter: rests}
	}
	var opened session
	if err := h.by.ask(ctx, func(c *githubactions.Client) (err error) {
		opened.heard = func(err error) error { return s.Accounts.Heard(h.by.credential, c, err) }
		opened.Session, err = c.OpenSession(ctx, h.githubID, s.Pool.Instance)
		return err
	}); err != nil {
		return nil, err
	}
	return opened, nil
}

// session is one at GitHub whose credential is told each of its errors, by which it is read again or
// rests.
type session struct {
	*githubactions.Session
	heard func(error) error
}

func (s session) Poll(ctx context.Context, room int) (githubactions.Update, error) {
	u, err := s.Session.Poll(ctx, room)
	u.AcquireError = s.heard(u.AcquireError)
	return u, s.heard(err)
}

func (s session) Handled(ctx context.Context, id int64) error {
	return s.heard(s.Session.Handled(ctx, id))
}

func (s session) Close(ctx context.Context) error { return s.heard(s.Session.Close(ctx)) }
func (s session) Leave(ctx context.Context) error { return s.heard(s.Session.Leave(ctx)) }

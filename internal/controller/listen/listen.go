// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package listen hears what GitHub says of a scale set for as long as somebody wants the
// set, whatever its messages hold and however often GitHub fails. It decides nothing of the
// runners: whoever does is told how many jobs the set has, what each message says and how
// each pass went.
package listen

import (
	"context"
	"log/slog"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
)

const (
	// opens is how long an opening has, with all that it asks before: more, and nobody
	// could tell it from a loop that stands still. The close before it and the store after it
	// have their own time, so two signs of life are up to three minutes and three quarters apart.
	opens = 3 * time.Minute
	// stores is how long the store has for what is written down at one time. It is longer than
	// the store itself waits, whose error says who keeps it waiting, and that of this limit does not.
	stores = 6 * time.Second
	// grace is how long what was going on when the stop came may still take. An opening that
	// is cut may have been done, and that session would keep the set from the next controller.
	grace = 5 * time.Second
)

// Session is one of a scale set at GitHub, as githubactions.Session is.
type Session interface {
	Assigned() int
	Poll(ctx context.Context, room int) (githubactions.Update, error)
	Handled(ctx context.Context, id int64) error
	Close(ctx context.Context) error
	Leave(ctx context.Context) error
}

// Loop listens to one scale set. Each of its functions is called by Run alone, one at a
// time, and none may outlast its context.
type Loop struct {
	// Open opens a session, in some minutes. It is given why the last one ended or did not
	// open, if any did: after githubactions.ErrRefused it has to read the credential again.
	Open func(ctx context.Context, last error) (Session, error)
	// Room is how many jobs the set may have, and what is closed when that is another number.
	// It is zero for a set that is to get no more of them and whose runners go on.
	Room func() (room int, changed <-chan struct{})
	// Taken is told how many jobs the set has, as a session opens or in a message of it. It
	// comes before the message is written down, and may not wait.
	Taken func(assigned int, opening bool)
	// Keep writes down what a message says, in some seconds, or how many jobs an opening says,
	// since no message has to come after it. Its error stops no message: one that the store
	// refuses each time would hide all that come after it.
	Keep func(ctx context.Context, u githubactions.Update) error
	// Beat is the sign of life. It is told how each pass went once its work is over, and
	// again each minute and at the end while the loop rests after it. It has some seconds too.
	Beat func(ctx context.Context, p Pass)
	Log  *slog.Logger
}

// Pass is one opening or one poll, with all that came of it.
type Pass struct {
	// Open says that the set has a session. One that GitHub does not answer for some minutes
	// is kept, so a short outage takes from the set neither its session nor its place. One is
	// not kept over a rest that GitHub asks for and that is longer than it keeps a silent one.
	Open bool
	// Heard says that GitHub answered a poll. An opening does not say so: a session that opens
	// and takes no poll serves nobody. A poll that was ended because there is another room says
	// nothing of it, and is no failure either.
	Heard bool
	// Failed is all that went wrong, or nil.
	Failed error
}

// Run listens until stop is closed. Then it ends a poll or a rest at once, gives anything
// else some seconds more, tells by a last sign that the set has no session, and meanwhile
// leaves it as Session.Leave does. That is 15 seconds at the most, and three more while other
// calls of the same client wait for its token. It gives nil when the set was left. Its error
// is why it was not, or why there was no session to do it by, and then GitHub may go on giving
// jobs to the set. When ctx ends, Run ends at once with the error of ctx and leaves everything
// as it is.
func (l *Loop) Run(ctx context.Context, stop <-chan struct{}) error {
	work, end := until(ctx, grace, stop, nil)
	defer end()
	on := &listener{Loop: l, stop: stop}
	for ctx.Err() == nil {
		select {
		case <-stop:
			return on.leave(ctx)
		default:
		}
		step := on.hear
		if on.session == nil || on.why != nil {
			step = on.open
		}
		p, pause := step(work)
		if work.Err() != nil {
			continue // What was cut is no failure, and nobody waits for it.
		}
		if p.Open && pause > keeps {
			p, pause = on.giveUp(p, pause, false)
		}
		on.beat(work, p)
		on.rest(work, p, pause)
	}
	return ctx.Err()
}

// until gives a context that ends some time after one of two is closed.
func until(ctx context.Context, more time.Duration, this, that <-chan struct{}) (context.Context, context.CancelFunc) {
	ctx, end := context.WithCancel(ctx)
	go func() {
		defer end()
		select {
		case <-ctx.Done():
			return
		case <-this:
		case <-that:
		}
		select {
		case <-ctx.Done():
		case <-time.After(more):
		}
	}()
	return ctx, end
}

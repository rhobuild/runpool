// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package listen

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
)

const (
	// patience is how long a session is kept that gives no good answer. GitHub refuses
	// another one for as long as it has this one, and by then it has let it go.
	patience = 5 * time.Minute
	// unusable is how many answers in a row that say nothing end a session. A message with
	// no id is the first one of each poll until GitHub has another, and the opening of a
	// session says the number that it hides.
	unusable = 3
)

var (
	// errRepeated is of a message that GitHub gives again in the session that handled it.
	errRepeated = errors.New("GitHub gave a message again that was handled")
	// errUncounted is of a message that could be read and does not say how many jobs there are.
	errUncounted = errors.New("GitHub gave a message with no number of jobs")
	// errUnopened is of a stop that came before the first opening, and errCut of one that
	// ended an opening.
	errUnopened = errors.New("the scale set had no session yet")
	errCut      = errors.New("the stop ended the opening of a session, which GitHub may have all the same")
)

// listener is a Loop that runs.
type listener struct {
	*Loop
	stop    <-chan struct{}
	session Session       // or nil
	why     error         // the session is given up, or none opened
	given   time.Time     // when the session was given up
	hears   bool          // and whether it was still answered
	told    string        // the failure that was logged last
	absent  time.Duration // the last rest after an opening that found nothing
	vain    time.Duration // the last rest after a session that GitHub ended before it served

	// These are of the session.
	last    int64     // the message that was handled last
	silent  time.Time // since when it was asked with no good answer
	useless int       // the answers in a row that say nothing
}

// open opens a session, whose number counts at once. One that was given up is closed only
// now, after the rest, so that a stop that comes meanwhile leaves it like any other. While it
// is answered it is left at zero, or GitHub would give the set jobs until another one opens.
// When that fails the close is tried again, since GitHub refuses the next one while it has this
// one, until it was silent for so long that GitHub has let it go. A second zero would break
// that silence.
func (on *listener) open(ctx context.Context) (p Pass, pause time.Duration) {
	if on.session != nil {
		over := on.session.Close
		if on.hears {
			over, on.hears = on.session.Leave, false
		}
		err := over(ctx)
		if err == nil || errors.Is(err, githubactions.ErrSessionLost) {
			err, on.session = nil, nil
		}
		if err != nil || ctx.Err() != nil {
			if time.Since(on.given) >= keeps {
				on.session = nil
			}
			return Pass{Failed: err}, restAfter(err)
		}
	}
	within, end := context.WithTimeout(ctx, opens)
	defer end()
	s, err := on.Open(within, on.why)
	if err != nil {
		if on.why = err; ctx.Err() != nil {
			on.why = errCut
		}
		return Pass{Failed: err}, max(restAfter(err), on.missing(err))
	}
	on.session, on.why, on.absent = s, nil, 0
	on.last, on.silent, on.useless = 0, time.Time{}, 0
	p = Pass{Open: true, Heard: true}
	assigned := s.Assigned()
	on.Taken(assigned, true)
	if assigned > 0 { // GitHub may say none of a set with jobs, and then the last number holds.
		p.Failed = on.keep(ctx, githubactions.Update{Assigned: assigned, Counted: true})
	}
	return p, 0
}

// hear waits for one message, and has GitHub forget it whatever it holds and whatever became
// of it here: one that stays would come first each time, and hide the others. Its number is
// taken before anything is written down, so a store that refuses hides no job.
func (on *listener) hear(ctx context.Context) (p Pass, pause time.Duration) {
	began := time.Now()
	u, cut, err := on.poll(ctx)
	held := time.Since(began) >= again // GitHub holds a poll that has nothing to tell.
	if err != nil && !cut {
		return on.fail(began, err)
	}
	if err == nil || held {
		on.silent, on.useless = time.Time{}, 0
	}
	if err != nil {
		return Pass{Open: true}, 0
	}
	p = Pass{Open: true, Heard: true}
	if u.ID == 0 {
		on.told, on.vain = "", 0
		if !cut && !held {
			pause = again
		}
		return p, pause
	}
	offers, repeated, uncounted := u.AcquireError, error(nil), error(nil)
	if cut {
		offers = nil
	}
	if u.ID <= on.last {
		repeated = errRepeated
	}
	if u.Counted {
		on.Taken(u.Assigned, false)
	} else if u.Unread == nil {
		uncounted = errUncounted
	}
	kept := on.keep(ctx, u)
	forgot := on.session.Handled(ctx, u.ID)
	on.last = u.ID
	p.Failed = all(u.Unread, uncounted, offers, repeated, kept, forgot)
	pause = max(restAfter(offers), restAfter(repeated), restAfter(forgot))
	// The opening of another session says a number that is lost, and no other message has to
	// come. One that GitHub refuses to forget is no reason: it would be the first of the next
	// session, and this one asks for what comes after it.
	if lost := errors.Is(forgot, githubactions.ErrSessionLost); lost || !u.Counted || ends(offers) {
		return on.giveUp(p, pause, !lost)
	}
	on.vain = 0
	if p.Failed == nil {
		on.told = ""
	}
	return p, pause
}

// poll announces the room of the set until it is another one or the stop comes, and says
// whether that ended it.
func (on *listener) poll(ctx context.Context) (u githubactions.Update, cut bool, err error) {
	room, changed := on.Room()
	ctx, end := until(ctx, 0, on.stop, changed)
	defer end()
	u, err = on.session.Poll(ctx, room)
	return u, ctx.Err() != nil, err
}

func (on *listener) keep(ctx context.Context, u githubactions.Update) error {
	ctx, end := context.WithTimeout(ctx, stores)
	defer end()
	return on.Keep(ctx, u)
}

// fail is of a poll that failed.
func (on *listener) fail(began time.Time, err error) (p Pass, pause time.Duration) {
	if on.silent.IsZero() {
		on.silent = began
	}
	on.useless++
	if !errors.Is(err, githubactions.ErrMalformed) && !errors.Is(err, githubactions.ErrBroken) {
		on.useless = 0
	}
	p, pause = Pass{Open: true, Failed: err}, restAfter(err)
	if on.useless >= unusable || ends(err) || time.Since(on.silent) >= patience {
		return on.giveUp(p, pause, on.useless >= unusable)
	}
	return p, pause
}

// giveUp ends the session by what failed in a pass, and says whether it is still answered.
func (on *listener) giveUp(p Pass, pause time.Duration, hears bool) (Pass, time.Duration) {
	on.why, on.given, on.hears = p.Failed, time.Now(), hears
	p.Open, pause = false, max(pause, again)
	if ends(p.Failed) {
		on.vain = longer(on.vain)
		pause = max(pause, on.vain)
	}
	return p, pause
}

// ends says whether an error of GitHub is of a session by which nothing more comes.
func ends(err error) bool {
	return errors.Is(err, githubactions.ErrSessionLost) || errors.Is(err, githubactions.ErrRefused)
}

// leave announces zero and closes the session, and tells at the same time that there is none:
// each has all of its time, however long the other takes.
func (on *listener) leave(ctx context.Context) error {
	told := make(chan struct{})
	go func() {
		defer close(told)
		on.beat(ctx, Pass{})
	}()
	defer func() { <-told }()
	switch {
	case on.session != nil:
		return on.session.Leave(ctx)
	case on.why != nil:
		return on.why
	default:
		return errUnopened
	}
}

// beat tells how a pass went, and logs each failure once for as long as it is the same.
func (on *listener) beat(ctx context.Context, p Pass) {
	if p.Failed != nil && p.Failed.Error() != on.told {
		on.told = p.Failed.Error()
		on.Log.Warn("a scale set is not heard as it should be", "error", p.Failed)
	}
	ctx, end := context.WithTimeout(ctx, stores)
	defer end()
	on.Beat(ctx, p)
}

// all joins some errors. One alone stays as it is, since the log says more of it.
func all(errs ...error) error {
	errs = slices.DeleteFunc(errs, func(err error) bool { return err == nil })
	if len(errs) == 1 {
		return errs[0]
	}
	return errors.Join(errs...)
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package listen

import (
	"context"
	"errors"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
)

const (
	// again is how long GitHub is left alone after a failure.
	again = 5 * time.Second
	// conflict is how long it is while another session has the set, which is that of a
	// controller that died. GitHub lets it go once it was silent for some time.
	conflict = 10 * time.Second
	// longest is the most between two openings that find nothing, or whose session does not
	// serve.
	longest = 5 * time.Minute
	// keeps is about how long GitHub keeps a session that asks nothing.
	keeps = time.Minute
	// The least and the most that GitHub is left alone when it asks to wait.
	limitLeast, limitMost = time.Minute, time.Hour
	// each is how long after one sign of life the next one comes in a rest. The last one is
	// at its end, since what follows may take minutes itself.
	each = time.Minute
)

// restAfter is how long GitHub is left alone after an error of it.
func restAfter(err error) time.Duration {
	if err == nil {
		return 0
	}
	pause := again
	if errors.Is(err, githubactions.ErrSessionConflict) {
		pause = conflict
	}
	if e, ok := errors.AsType[*githubactions.Error](err); ok {
		pause = max(pause, min(e.RetryAfter, limitMost))
	}
	if errors.Is(err, githubactions.ErrLimited) {
		pause = max(pause, limitLeast)
	}
	return pause
}

// missing is how long the next opening waits when the set, its group or the credential is
// not there. It goes on, since what is missing may come back.
func (on *listener) missing(err error) time.Duration {
	if !errors.Is(err, githubactions.ErrNotFound) && !errors.Is(err, githubactions.ErrNoGroup) && !errors.Is(err, githubactions.ErrRefused) {
		return 0
	}
	on.absent = longer(on.absent)
	return on.absent
}

// longer is twice the last rest, since every try spends what all the sets of a credential
// may ask.
func longer(last time.Duration) time.Duration { return min(max(2*last, again), longest) }

// rest lets some time pass, unless the stop comes. The sign of life goes on, or a limit of an
// hour would look like a loop that stands still.
func (on *listener) rest(ctx context.Context, p Pass, pause time.Duration) {
	p.Heard = false
	for end := time.Now().Add(pause); ; {
		left := time.Until(end)
		if left <= 0 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-on.stop:
			return
		case <-time.After(min(left, each)):
		}
		on.beat(ctx, p)
	}
}

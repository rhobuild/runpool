// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// The groups of news. Those of the links and of the next hops are among them because the
// kernel takes out the routes of a link that goes down, or by a next hop that leaves, and has
// no news of each.
const (
	newsOfLinks     = 1
	newsOfAddresses = 5
	newsOfRoutes    = 7
	newsOfRules     = 8
	newsOfNextHops  = 32

	news = 1<<(newsOfLinks-1) | 1<<(newsOfAddresses-1) | 1<<(newsOfRoutes-1) | 1<<(newsOfRules-1) | 1<<(newsOfNextHops-1)
)

// pause is what passes at least between two calls, so that news that never rest, whoever makes
// them, are not work that never rests.
const pause = time.Second

func hear(ctx context.Context, open opener, changed func()) error {
	s, err := open(ctx, news)
	if err != nil {
		return fmt.Errorf("the news of the networks: %w", err)
	}
	defer s.close()
	call := make(chan struct{}, 1)
	call <- struct{}{} // What changed before this moment made no news.
	ended := make(chan error, 1)
	// The socket is read while changed runs, so that the kernel does not run out of room.
	go func() {
		for {
			// What was lost is news too, and what the rest says is not read.
			if _, err := next(s); err != nil && !errors.Is(err, errLost) {
				ended <- err
				return
			}
			select {
			case call <- struct{}{}:
			default: // The call that is to come finds this too.
			}
		}
	}()
	for {
		select {
		case <-call:
			if ctx.Err() == nil { // The end of the context and a call may both be here.
				changed()
			}
		case err := <-ended:
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("the news of the networks ended: %w", err)
		}
		select {
		case <-time.After(pause):
		case <-ctx.Done():
		}
	}
}

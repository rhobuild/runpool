// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package live

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// Every is the time from one call to the next for a program that asks for an hour. It
// makes some 1,030 calls in it, so four side by side stay under the 5,000 requests that
// GitHub gives an App, and leave room for the calls that take more than one. A program
// that ends in minutes may take less.
const Every = 3500 * time.Millisecond

// pace is the one way to GitHub's REST API, but for the three requests with which
// a client of the scale sets begins. It lets a call go when its time comes, in the
// order in which they came, and none while GitHub wants none.
type pace struct {
	// ahead has the call that goes next, and the others wait for its place. If it were
	// whoever wakes first, those that ask again and again would leave one of them with no
	// turn, and what it asks for would come too late.
	ahead chan struct{}
	every time.Duration // from one call to the next

	mu   sync.Mutex
	next time.Time     // before it nothing is asked
	wait time.Duration // the last one that GitHub asked for, until it answers again
}

// ask makes one call when its turn comes. A call that is refused is not made
// again here: whoever asked has to know that its time is lost.
func (p *pace) ask(ctx context.Context, call func() error) error {
	if err := p.turn(ctx); err != nil {
		return err
	}
	err := call()
	p.hear(err)
	return err
}

func (p *pace) turn(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case p.ahead <- struct{}{}:
		defer func() { <-p.ahead }()
	}
	for ctx.Err() == nil {
		p.mu.Lock()
		wait := time.Until(p.next)
		if wait <= 0 {
			p.next = time.Now().Add(p.every)
		}
		p.mu.Unlock()
		if wait <= 0 {
			return nil
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
	return ctx.Err()
}

// hear holds every request until the time that GitHub names when it had too
// many. If it goes on refusing, each wait is at least twice the last one, since
// GitHub may shut out whoever insists.
func (p *pace) hear(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err == nil {
		p.wait = 0
	}
	if refusal, ok := errors.AsType[*rest.StatusError](err); ok && !refusal.Until.IsZero() {
		p.wait = max(time.Until(refusal.Until), 2*p.wait)
		if until := time.Now().Add(p.wait); until.After(p.next) {
			p.next = until
		}
	}
}

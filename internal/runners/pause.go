// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	// probes is after how many failures in a row the next start is a probe, so that the
	// jobs of the set stay at GitHub until one is seen to start.
	probes = 3
	// The least and the most that GitHub is left alone when it asks to wait.
	holdsLeast, holdsMost = time.Minute, time.Hour
)

// Wait is how long a scale set starts nobody after some failures in a row.
func Wait(failures int) time.Duration {
	waits := [...]time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute}
	return waits[min(max(failures, 1), len(waits))-1]
}

// Standing is how the last starts of a scale set went, as its row has it.
type Standing struct {
	Failures     int // in a row
	StartRetryAt time.Time
}

// bound holds the wait that a row gives to that of its failures, by the clock of this
// program. The row has a moment, and a clock that was put back since would make the set
// wait for the difference too.
func (s Standing) bound() Standing {
	if left := time.Until(s.StartRetryAt); left > 0 {
		s.StartRetryAt = time.Now().Add(min(left, Wait(s.Failures)))
	}
	return s
}

// Hold is until when GitHub asked to wait. Whatever asks with one credential has the
// same one, since the limit is of the credential. It is in memory alone: after a restart
// GitHub says it again.
type Hold struct {
	mu    sync.Mutex
	until time.Time
}

// Until is when GitHub may be asked again. It is in the past when nothing holds.
func (h *Hold) Until() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.until
}

// Heard reads in an answer whether GitHub asks to wait.
func (h *Hold) Heard(err error) (asks bool) {
	limited, asks := errors.AsType[*Limited](err)
	if asks {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.until = later(h.until, time.Now().Add(min(max(limited.For, holdsLeast), holdsMost)))
	}
	return asks
}

// access gives who asks GitHub about the set, the pause of his credential, and from when on he
// may. While nobody knows the credential that is always some time from now.
func (l *Life) access() (g GitHub, hold *Hold, from time.Time) {
	if g, hold = l.GitHub(); g == nil {
		return nil, nil, time.Now().Add(each)
	}
	return g, hold, hold.Until()
}

// awaitAccess lasts until GitHub may be asked. The credential may be another one by then, with a
// pause of its own, so it is looked at each minute.
func (l *Life) awaitAccess(ctx context.Context) (GitHub, *Hold, error) {
	for {
		g, hold, from := l.access()
		left := time.Until(from)
		if left <= 0 {
			return g, hold, ctx.Err()
		}
		if err := rest(ctx, min(left, each)); err != nil {
			return nil, nil, err
		}
	}
}

// pause is when a scale set may start its next runner. What failed on the machine and
// what failed for another reason are counted apart: a probe shows whether the machine
// starts a runner, and would say nothing of the other.
type pause struct {
	mu      sync.Mutex
	machine Standing
	other   Standing
}

func (p *pause) next() (Purpose, time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	purpose := Job
	if p.machine.Failures >= probes {
		purpose = Probe
	}
	return purpose, later(p.machine.StartRetryAt, p.other.StartRetryAt)
}

// fail counts one more failure of a kind, and gives how long the next start waits.
func (p *pause) fail(of *Standing) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	of.Failures++
	wait := Wait(of.Failures)
	of.StartRetryAt = time.Now().Add(wait)
	return wait
}

// mend ends the failures of a kind, and says whether there were any.
func (p *pause) mend(of *Standing) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	failed := of.Failures > 0
	*of = Standing{}
	return failed
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// rest waits, and gives why when the context ends first.
func rest(ctx context.Context, long time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(long):
		return nil
	}
}

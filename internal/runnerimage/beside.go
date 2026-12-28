// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/runners"
)

// try is something that is done until it goes well: to know which digest a tag has, to have an
// image here, to have it checked, or to have the machine without one.
type try struct {
	work     *work     // that goes on now, or nil
	at       time.Time // before which it is not tried again
	failures int       // in a row
	wrong    ErrorInfo // what failed last
	told     told
}

// again has it tried after a wait that grows with its failures.
func (t *try) again() {
	t.failures++
	t.at = time.Now().Add(wait(t.failures))
}

// well ends what had failed.
func (t *try) well() { t.failures, t.at, t.wrong, t.told = 0, time.Time{}, ErrorInfo{}, nil }

// leave ends the work that goes on, and what it finds is kept by nobody.
func (t *try) leave() {
	if t.work != nil {
		t.work.stop(context.Canceled)
		t.work = nil
	}
}

// wait is how long after some failures in a row the next try comes. A check takes the room of a
// job, and a registry counts what it is asked, so what goes on failing comes once an hour.
func wait(failures int) time.Duration {
	if failures > 5 {
		return time.Hour
	}
	return runners.Wait(failures)
}

// work goes on beside the loop, so that whatever takes long holds up nothing else.
type work struct{ stop context.CancelCauseFunc }

// begin starts the work of a try. What it gives is called by the loop, unless the try left it
// meanwhile.
type begin func(t *try, do func(ctx context.Context) (keep func()))

func (k *Keeper) beginning(ctx context.Context, all *sync.WaitGroup) begin {
	return func(t *try, do func(ctx context.Context) (keep func())) {
		of, stop := context.WithCancelCause(ctx)
		w := &work{stop}
		t.work = w
		all.Go(func() {
			defer stop(nil)
			keep := do(of)
			select {
			case <-ctx.Done():
			case k.done <- func() {
				if t.work == w {
					t.work = nil
					keep()
				}
			}:
			}
		})
	}
}

// within bounds what is waited for, and its end says so.
func within(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, limit, fmt.Errorf("it did not end in %s", limit))
}

// why gives the reason for which a context ended in place of the error that came of that. It is
// asked before the work ends, which ends the context too.
func why(ctx context.Context, err error) error {
	if err != nil && ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

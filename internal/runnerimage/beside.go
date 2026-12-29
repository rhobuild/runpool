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
	work      *work     // that goes on now, or nil
	at        time.Time // before which it is not tried again, but for what next says
	failures  int       // in a row
	ofMachine bool      // this machine is what failed last, and neither the image nor its registry
	byEngine  bool      // the engine asked a registry for it, which it may reach by other settings once it begins again
	began     time.Time // the last one, and
	ended     time.Time // when it failed
	hurried   int       // how many did not wait until their time
	wrong     ErrorInfo // what failed last
	told      told
}

// again has it tried after a wait that grows with its failures.
func (t *try) again() {
	t.failures++
	t.rest(wait(t.failures))
}

// rest leaves it for some time. Whoever knows what may end that sooner says so after it.
func (t *try) rest(long time.Duration) {
	t.ended, t.ofMachine, t.byEngine = time.Now(), false, false
	t.at = t.ended.Add(long)
}

// next is when it is tried again. What this machine failed waits no longer once the machine got well,
// and what a registry did not give once the engine began again, if that was after the try began. A
// machine that comes and goes would have a registry asked at each turn, so only the first one of those
// comes at once, and the others after a wait of their own that grows.
func (t *try) next(mended, begun time.Time) time.Time {
	if !(t.ofMachine && mended.After(t.began)) && !(t.byEngine && begun.After(t.began)) {
		return t.at
	}
	soon := t.ended
	if t.hurried > 0 {
		soon = soon.Add(wait(t.hurried))
	}
	if soon.Before(t.at) {
		return soon
	}
	return t.at
}

// well ends what had failed.
func (t *try) well() { *t = try{work: t.work, began: t.began} }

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
		if t.work, t.began = w, time.Now(); t.began.Before(t.at) {
			t.hurried++
		}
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

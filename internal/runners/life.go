// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

const (
	// again is how long the book or the machine is left before it is asked once more.
	again = 5 * time.Second
	// removes is how long one try to remove a runner may take, and stops one to end it,
	// which is longer than the time that any runner has to cancel its job.
	removes, stops = 30 * time.Second, 5 * time.Minute
)

// Parts is what the runners of one scale set are led with.
type Parts struct {
	Book    Book
	Machine Machine
	GitHub  GitHub
	Hold    *Hold         // of the credential that GitHub is asked with
	Crew    *Crew         // of the machine
	Set     int64         // the row of the scale set
	Lasts   time.Duration // how long a runner has from its order
	Log     *slog.Logger
}

// Life leads the runners of one scale set.
type Life struct {
	Parts
	began time.Time
	pause pause

	mu  sync.Mutex
	led map[int64]*led
	// idle is when GitHub last let a runner go that had waited for a job until its limit.
	idle time.Time
}

// New begins to lead the runners of a set, whose last starts went as its row says.
func New(p Parts, last Standing) *Life {
	return &Life{Parts: p, began: time.Now(), pause: pause{machine: last.bound()}, led: map[int64]*led{}}
}

// Next says for what the set may start its next runner, and when. Until then, and while it
// is for a proof, the set takes no job.
func (l *Life) Next() (Purpose, time.Time) {
	purpose, at := l.pause.next()
	return purpose, later(at, l.Hold.Until())
}

// Start makes a runner that Crew.Add just wrote down, and leads it to its end as Lead does.
func (l *Life) Start(ctx context.Context, r Runner) {
	one := lead(r)
	one.starts = true
	l.lead(ctx, one)
}

// Lead takes a runner of an earlier controller from where its row stands to its end, and
// comes back when neither the machine nor GitHub has it. No error ends a runner that may
// have a job: what fails is asked again. When the context ends everything stays as it is,
// for the next controller, which takes away one that was still being made. It does nothing
// for one that is led already.
func (l *Life) Lead(ctx context.Context, r Runner) {
	if l.Crew.claim(r.Name) {
		l.lead(ctx, lead(r))
	}
}

func (l *Life) lead(ctx context.Context, one *led) {
	defer l.Crew.release(one.Name)
	if one.State == Gone { // Only GitHub may have it, and it waits for nobody else.
		l.leave(ctx, one)
		return
	}
	l.mu.Lock()
	l.led[one.ID] = one
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.led, one.ID)
	}()

	running, over := context.WithCancel(ctx)
	defer over()
	var beside sync.WaitGroup
	beside.Go(func() { one.ready.then(running, func() { l.worked(ctx, one) }) })
	beside.Go(func() { one.busy.then(running, func() { l.works(ctx, one) }) })
	beside.Go(func() { l.limit(running, one) })
	beside.Go(func() { l.back(running, one) })
	exit, err := l.run(ctx, one)
	over()
	beside.Wait()
	if ctx.Err() != nil {
		return
	}
	end := one.end(exit, err)
	l.judge(ctx, one, end, err)
	l.write(ctx, one, "its end", func(ctx context.Context) error { return l.Book.Ended(ctx, one.ID, end) })
	// Its place waits for the machine alone: a GitHub that does not answer would keep it.
	beside.Go(func() { l.leave(ctx, one) })
	if l.insist(ctx, one, "remove it from the machine", soon, func(ctx context.Context) error {
		ctx, enough := context.WithTimeout(ctx, removes)
		defer enough()
		return l.Machine.Remove(ctx, one.Name)
	}) {
		l.write(ctx, one, "that it is gone", func(ctx context.Context) error { return l.Book.Gone(ctx, one.ID) })
	}
	beside.Wait()
}

// run stays with a runner until it ends.
func (l *Life) run(ctx context.Context, one *led) (exit Exit, err error) {
	tell := Tell{Busy: one.busy.come, Trouble: func(err error) { l.trouble(one, "lead it", err) }}
	switch {
	case one.starts:
		exit, err = l.Machine.Run(ctx, one.Runner, func(ctx context.Context) (secret.Text, error) { return l.order(ctx, one) }, tell)
	case one.State == Ordered:
		exit, err = l.Machine.Stay(ctx, one.Name, tell)
	default:
		return exit, ErrNotThere // It has no job to lose, and is only taken away.
	}
	if one.hasOrder() && err != nil && !errors.Is(err, ErrNotThere) {
		l.insist(ctx, one, "take it up again", soon, func(ctx context.Context) error {
			if exit, err = l.Machine.Stay(ctx, one.Name, tell); errors.Is(err, ErrNotThere) {
				return nil
			}
			return err
		})
	}
	return exit, err
}

// Why a runner that is ready gets no order, when nothing went wrong.
var (
	errProof = errors.New("it is a proof")
	errTaken = errors.New("it was taken back")
	errHeld  = errors.New("GitHub asked to wait")
)

// order gives a runner that is ready its credential. GitHub is asked for it only now, so a
// start that fails leaves nothing there, and it leaves only once that is written down.
func (l *Life) order(ctx context.Context, one *led) (none secret.Text, err error) {
	one.ready.come()
	if err := l.Book.Ready(ctx, one.ID); err != nil {
		return none, l.refused(ctx, one, "write down that it is ready", err)
	}
	switch {
	case one.Purpose == Proof:
		return none, errProof
	case one.isDropped():
		return none, errTaken
	case time.Until(l.Hold.Until()) > 0:
		return none, errHeld
	}
	one.asked = true
	number, credential, err := l.GitHub.NewRunner(ctx, one.Name)
	if err != nil {
		return none, l.refused(ctx, one, "ask GitHub for the runner", err)
	}
	one.Ordered = time.Now().Truncate(tick) // As the book has it, by which its wait is over.
	deadline := one.Ordered.Add(l.Lasts)
	if !one.give(number) {
		return none, errTaken
	}
	if err := l.Book.Ordered(ctx, one.ID, number, deadline); err != nil {
		one.withhold()
		return none, l.refused(ctx, one, "write down its order", err)
	}
	one.Deadline = deadline
	one.until <- deadline
	return credential, nil
}

// refused is of a runner that the machine started and that got no order. The set waits as
// after a start that failed, and with no proof, or as long as GitHub asks.
func (l *Life) refused(ctx context.Context, one *led, what string, err error) error {
	if ctx.Err() != nil {
		return err // The controller stops, and the next one takes the runner away.
	}
	if !l.Hold.Heard(err) {
		l.pause.fail(&l.pause.other)
	}
	l.trouble(one, what, err)
	return err
}

// judge says what the end of a runner tells of the next start.
func (l *Life) judge(ctx context.Context, one *led, end End, err error) {
	switch {
	case one.starts && !one.ready.came():
		l.trouble(one, "start it", err)
		wait := l.pause.fail(&l.pause.machine)
		l.write(ctx, one, "that a start failed", func(ctx context.Context) error { return l.Book.StartFailed(ctx, l.Set, wait) })
	case !one.hasOrder(): // Why it got none is told, and nothing of it is a failure of the machine.
	case err != nil:
		l.trouble(one, "nobody saw how it ended", err)
	case end.Outcome == TakenBack:
		l.pause.mend(&l.pause.other)
		if !one.hadJob() && one.freed.Sub(one.Ordered) >= idleLimit {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.idle = later(l.idle, one.freed)
		}
	case end.NoJob && end.Outcome == "":
		// Its program does not work, and a proof would not show it, since it has no order.
		l.pause.fail(&l.pause.other)
		l.trouble(one, "it ended by itself and never had a job", fmt.Errorf("its code is %d", *end.Exit))
	}
}

// noneWaited is a moment at which no job of the set waited, for Number.Proved: GitHub would have
// given it to a runner that it let go then. It is told before the row of that runner ends.
func (l *Life) noneWaited() time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.idle
}

// worked is of a runner that the machine started.
func (l *Life) worked(ctx context.Context, one *led) {
	if l.pause.mend(&l.pause.machine) {
		l.write(ctx, one, "that a start went well", func(ctx context.Context) error { return l.Book.StartWorked(ctx, l.Set) })
	}
}

// works is of a runner that has a job.
func (l *Life) works(ctx context.Context, one *led) {
	l.pause.mend(&l.pause.other)
	l.write(ctx, one, "that it has a job", func(ctx context.Context) error { return l.Book.Busy(ctx, one.ID) })
}

// limit stops a runner when its order ends, or sooner when GitHub closed its job. Each of
// the two is written down, so no restart moves it.
func (l *Life) limit(ctx context.Context, one *led) {
	var first time.Time
	var over <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case until := <-one.until:
			first = sooner(first, until)
			over = time.After(time.Until(first))
		case <-over:
			l.stop(ctx, one)
			return
		}
	}
}

// closed is of a runner whose job GitHub closed. It does nothing for one that is not led.
func (l *Life) closed(id int64, at time.Time) {
	l.mu.Lock()
	one := l.led[id]
	l.mu.Unlock()
	if one != nil {
		one.close(at)
	}
}

func (l *Life) stop(ctx context.Context, one *led) {
	l.insist(ctx, one, "stop it", soon, func(ctx context.Context) error {
		ctx, enough := context.WithTimeout(ctx, stops)
		defer enough()
		return l.Machine.Stop(ctx, one.Name)
	})
}

func (l *Life) write(ctx context.Context, one *led, what string, do func(context.Context) error) {
	l.insist(ctx, one, "write down "+what, soon, do)
}

func soon(int) time.Duration { return again }

// insist does something until it is done or the context ends, and waits longer or not
// after some failures. It tells each reason once, and not at each try.
func (l *Life) insist(ctx context.Context, one *led, what string, wait func(failures int) time.Duration, do func(context.Context) error) (done bool) {
	told := ""
	for failures := 1; ; failures++ {
		err := do(ctx)
		if err == nil {
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		if err.Error() != told {
			told = err.Error()
			l.trouble(one, what, err)
		}
		if errors.Is(err, ErrOver) || rest(ctx, wait(failures)) != nil {
			return false
		}
	}
}

func (l *Life) trouble(one *led, what string, err error) {
	l.Log.Warn("a runner has trouble", "runner", one.Name, "in", what, "error", err)
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

const (
	// again is how long the book or the machine is left before it is asked once more.
	again = 5 * time.Second
	// removes is how long one try to remove a runner may take, and stops one to end it: the machine
	// gives the runner its time, and may be slow beside that.
	removes, stops = 30 * time.Second, Ends + 4*time.Minute
	// While the book does not have how a runner finished, only its containers would say it after a
	// kill. They stay for as long as tells after the book refused, since they may be what fills its
	// disk, and for as long as answers more while it gives no answer, since it may only be slow.
	tells, answers = 15 * time.Second, 5 * time.Minute
	// grace is how long the book may still be asked once the controller stops.
	grace = 5 * time.Second
)

// Parts is what the runners of one scale set are led with, or those of none.
type Parts struct {
	Book       Book
	Machine    Machine
	GitHub     Access
	Crew       *Crew // of the machine
	ScaleSetID int64 // the row of the scale set, or zero
	// Wake is told each time that the book took a step of a runner, since the set may start another.
	// It may not wait.
	Wake func()
	Log  *slog.Logger
}

// Life leads the runners of one scale set, or those of none.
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
// is for a probe, the set takes no job.
func (l *Life) Next() (Purpose, time.Time) {
	purpose, at := l.pause.next()
	_, _, from := l.access()
	return purpose, later(at, from)
}

// Start makes a runner that Crew.Add just wrote down, and leads it to its end as Lead does. Once it
// is registered it lasts for so long at the most.
func (l *Life) Start(ctx, writing context.Context, r Runner, lasts time.Duration) {
	one := lead(r)
	one.starts, one.lasts = true, lasts
	l.lead(ctx, writing, one)
}

// try leads as Start does a runner of a Trial, with which somebody else does what he wants.
func (l *Life) try(ctx, writing context.Context, r Runner, do func(context.Context, Runner)) {
	one := lead(r)
	one.try = do
	l.lead(ctx, writing, one)
}

// Lead takes a runner of an earlier controller from where its row stands to its end, and
// comes back when neither the machine nor GitHub has it, and the book says so. No error ends
// a runner that may have a job: what fails is asked again. When ctx ends everything stays as
// it is, for the next controller, which takes away one that was still being made. What the book
// does not have by then it is asked to take once more, for which writing has to go on for a while
// after ctx. Lead does nothing for one that is led already.
func (l *Life) Lead(ctx, writing context.Context, r Runner) {
	if l.Crew.claim(r.Name) {
		l.lead(ctx, writing, lead(r))
	}
}

func (l *Life) lead(ctx, writing context.Context, one *led) {
	one.written.ctx = writing
	defer l.release(one)
	l.mu.Lock()
	l.led[one.ID] = one
	l.mu.Unlock()
	if one.State == Removed { // Only GitHub may have it, and it waits for nobody else.
		l.deregister(ctx, one)
		return
	}

	running, over := context.WithCancel(ctx)
	defer over()
	var beside sync.WaitGroup
	beside.Go(func() { one.busy.then(running, func() { l.works(ctx, one) }) })
	beside.Go(func() { l.limit(running, one) })
	beside.Go(func() { l.awaitScaleDown(running, one) })
	exit, err := l.run(ctx, one)
	over()
	beside.Wait()
	if ctx.Err() != nil {
		return
	}
	end := one.end(exit, err)
	var finished <-chan struct{}
	if one.State != Finished { // Or the book has how it did, since an earlier controller.
		end.Failed, end.Vain = l.judge(one, end, err)
		one.finish(end)
		finished = l.write(ctx, one, "that it is finished", func(ctx context.Context) error { return l.Book.MarkRunnerFinished(ctx, one.ID, end) })
	}
	// Its place waits for the machine and the book alone: a GitHub that does not answer would keep it.
	beside.Go(func() { l.deregister(ctx, one) })
	if finished != nil {
		l.outlast(ctx, one, end, finished)
	}
	if l.insist(ctx, one, "remove it from the machine", soon, func(ctx context.Context) error {
		ctx, enough := context.WithTimeout(ctx, removes)
		defer enough()
		return l.Machine.Remove(ctx, one.Name)
	}) {
		l.Crew.cleared(one.Name)
		l.write(ctx, one, "that it is removed", func(ctx context.Context) error { return l.Book.MarkRunnerRemoved(ctx, one.ID) })
	}
	beside.Wait()
}

// outlast has the containers of a runner stay until the book has how it finished, or for as long
// as answers and tells say. Then the log is what has it.
func (l *Life) outlast(ctx context.Context, one *led, end End, finished <-chan struct{}) {
	select {
	case <-finished:
	case <-one.refused.is:
	case <-time.After(answers):
	}
	select {
	case <-finished:
	case <-time.After(tells):
		if ctx.Err() == nil { // A controller that stops removes nothing.
			l.Log.Warn("a runner leaves the machine before the book has how it finished", "runner", one.Name, "end", end)
		}
	}
}

// release lets a runner go once nothing of it is left to write, or a Keeper would find its row and
// have it led twice.
func (l *Life) release(one *led) {
	one.written.wait()
	if left := one.written.left; len(left) > 0 {
		l.Log.Warn("the controller ends before the book has all of a runner", "runner", one.Name, "left", strings.Join(left, ", "), "error", one.written.why)
	}
	l.mu.Lock()
	delete(l.led, one.ID)
	l.mu.Unlock()
	l.Crew.release(one.Name)
}

// run stays with a runner until it finishes.
func (l *Life) run(ctx context.Context, one *led) (exit Exit, err error) {
	tell := Tell{Busy: one.busy.come, Trouble: func(err error) { l.trouble(one, "lead it", err) }}
	switch {
	case one.try != nil:
		one.try(ctx, one.Runner)
		return exit, errProbe // How its containers ended is known to whoever tried it.
	case one.starts:
		exit, err = l.Machine.Run(ctx, one.Runner, func(ctx context.Context) (secret.Text, error) { return l.register(ctx, one) }, tell)
	case one.State == Registered:
		exit, err = l.Machine.Stay(ctx, one.Name, tell)
	default:
		return exit, ErrNotThere // It has no job to lose, and is only taken away.
	}
	if one.isRegistered() && err != nil && !errors.Is(err, ErrNotThere) {
		l.insist(ctx, one, "take it up again", soon, func(ctx context.Context) error {
			if exit, err = l.Machine.Stay(ctx, one.Name, tell); errors.Is(err, ErrNotThere) {
				return nil
			}
			return err
		})
	}
	return exit, err
}

// Why a provisioned runner gets no credential, when nothing went wrong.
var (
	errProbe      = errors.New("it is a probe")
	errScaledDown = errors.New("it was one too many")
	errHeld       = errors.New("GitHub may not be asked now")
)

// register gives a provisioned runner its credential. GitHub is asked for it only now, so a
// start that fails leaves nothing there, and it leaves only once that is written down.
func (l *Life) register(ctx context.Context, one *led) (none secret.Text, err error) {
	one.started = true
	l.pause.mend(&l.pause.machine)
	if err := l.Book.MarkRunnerProvisioned(ctx, one.ID); err != nil {
		return none, l.noCredential(ctx, one, "write down that it is provisioned", err, time.Time{})
	}
	l.Wake()
	github, hold, from := l.access()
	switch {
	case one.Purpose == Probe:
		return none, errProbe
	case one.isDropped():
		return none, errScaledDown
	case time.Until(from) > 0:
		return none, errHeld
	}
	one.asked = true
	githubID, credential, err := github.NewRunner(ctx, one.Name)
	if err != nil {
		var until time.Time
		if hold.Heard(err) {
			until = hold.Until()
		}
		return none, l.noCredential(ctx, one, "ask GitHub for the runner", err, until)
	}
	one.RegisteredAt = time.Now().Truncate(tick) // As the book has it, by which its wait is over.
	stopDueAt := one.RegisteredAt.Add(one.lasts)
	if !one.give(githubID) {
		return none, errScaledDown
	}
	if err := l.Book.MarkRunnerRegistered(ctx, one.ID, githubID, stopDueAt); err != nil {
		one.withhold()
		return none, l.noCredential(ctx, one, "write down that it is registered", err, time.Time{})
	}
	one.StopDueAt = stopDueAt
	one.until <- stopDueAt
	return credential, nil
}

// noCredential is of a runner that the machine started and that got none. The set waits as after
// a start that failed, and with no probe, or until GitHub may be asked when it said until when.
func (l *Life) noCredential(ctx context.Context, one *led, what string, err error, until time.Time) error {
	if ctx.Err() != nil {
		return err // The controller stops, and the next one takes the runner away.
	}
	wait := time.Until(until)
	if wait <= 0 {
		wait = l.pause.fail(&l.pause.other)
	}
	one.vain = &Vain{Why: what + ": " + err.Error(), Wait: wait}
	l.trouble(one, what, err)
	return err
}

// judge says what the end of a runner tells of the next one: how its start failed, or why it took no
// job.
func (l *Life) judge(one *led, end End, err error) (*StartFailure, *Vain) {
	switch {
	case one.starts && !one.started:
		l.trouble(one, "start it", err)
		return &StartFailure{Wait: l.pause.fail(&l.pause.machine), OfImage: errors.Is(err, ErrUnfit)}, nil
	case !one.isRegistered(): // Nothing of it is a failure of the machine.
		return nil, one.vain
	case err != nil:
		l.trouble(one, "learn how it finished", err)
	case end.StopReason == ScaledDown:
		l.pause.mend(&l.pause.other)
		if !one.hadJob() && one.freed.Sub(one.RegisteredAt) >= idleLimit {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.idle = later(l.idle, one.freed)
		}
	case end.NoJob && end.StopReason == "":
		// Its program does not work, and a probe would not show it, since it is never registered.
		const what = "it finished by itself and never had a job"
		code := fmt.Errorf("its code is %d", *end.ExitCode)
		l.trouble(one, what, code)
		return nil, &Vain{Why: what + ": " + code.Error(), Wait: l.pause.fail(&l.pause.other)}
	}
	return nil, nil
}

// noneWaited is a moment at which no job of the set waited, for Number.Shown: GitHub would have
// given it to a runner that it let go then. It is told before known says that it finished.
func (l *Life) noneWaited() time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.idle
}

// whom adds the runners that are led now.
func (l *Life) whom(all map[int64]*led) {
	l.mu.Lock()
	defer l.mu.Unlock()
	maps.Copy(all, l.led)
}

// works is of a runner that has a job.
func (l *Life) works(ctx context.Context, one *led) {
	l.pause.mend(&l.pause.other)
	at := time.Now()
	l.write(ctx, one, "that it has a job", func(ctx context.Context) error { return l.Book.RecordRunnerBusy(ctx, one.ID, at) })
}

// limit stops a runner when that is due, or sooner when GitHub completed its job. Each of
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

// completed is of a runner whose job GitHub completed. It does nothing for one that is not led.
func (l *Life) completed(id int64, at time.Time) {
	l.mu.Lock()
	one := l.led[id]
	l.mu.Unlock()
	if one != nil {
		one.complete(at)
	}
}

func (l *Life) stop(ctx context.Context, one *led) {
	l.insist(ctx, one, "stop it", soon, func(ctx context.Context) error {
		ctx, enough := context.WithTimeout(ctx, stops)
		defer enough()
		return l.Machine.Stop(ctx, one.Name)
	})
}

func soon(int) time.Duration { return again }

// insist does something until it is done or the context ends, and waits longer or not
// after some failures.
func (l *Life) insist(ctx context.Context, one *led, what string, wait func(failures int) time.Duration, do func(context.Context) error) (done bool) {
	var told reasons
	for failures := 1; ctx.Err() == nil; failures++ {
		err := do(ctx)
		if err == nil {
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		if told.news(err) {
			l.trouble(one, what, err)
		}
		if errors.Is(err, ErrOver) || rest(ctx, wait(failures)) != nil {
			return false
		}
	}
	return false
}

func (l *Life) trouble(one *led, what string, err error) {
	l.Log.Warn("a runner has trouble", "runner", one.Name, "in", what, "error", err)
}

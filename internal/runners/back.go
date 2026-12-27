// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"time"
)

const (
	// listens is how long a runner is heard after GitHub let it go, since GitHub has let
	// one go in the middle of its job.
	listens = 5 * time.Second
	// round is how long a controller hears before it takes back a runner that has its
	// order. One with a job says so each minute, and the first word may be lost.
	round = 70 * time.Second
)

// TakeBack ends a runner that Tally.Back names, unless it turns out to have a job. It does
// not wait. One that stays may be named again.
func (l *Life) TakeBack(id int64) {
	l.mu.Lock()
	one := l.led[id]
	l.mu.Unlock()
	if one == nil {
		return
	}
	select {
	case one.take <- struct{}{}:
	default: // It is being taken back already.
	}
}

func (l *Life) back(ctx context.Context, one *led) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-one.take:
			if one.taken = l.takes(ctx, one); one.taken {
				return
			}
		}
	}
}

// takes says whether a runner was taken back. One with no order has no job, so nobody is
// asked. Any other is GitHub's to give, and stays when it refuses or fails. Its word is not
// enough: the runner is heard for a while more, and goes on if it says that it has a job.
func (l *Life) takes(ctx context.Context, one *led) bool {
	number, dropped := one.drop()
	if dropped {
		return true
	}
	if one.hadJob() || time.Since(l.began) < round || time.Until(l.Hold.Until()) > 0 {
		return false
	}
	var left bool
	var err error
	one.freed = time.Now()
	answered := make(chan struct{})
	go func() { // An answer may come late although nobody waits for it, and would keep the place.
		defer close(answered)
		left, err = l.GitHub.RemoveRunner(ctx, number)
	}()
	select {
	case <-answered:
	case <-ctx.Done():
		return true // Its program ends once GitHub lets it go, which may be before the answer is here.
	}
	if err != nil && ctx.Err() != nil {
		return true
	}
	if l.Hold.Heard(err); err != nil {
		l.trouble(one, "ask GitHub to let it go", err)
		return false
	}
	if one.left = left; !left {
		return false
	}
	select {
	case <-ctx.Done():
	case <-one.busy.is:
	case <-time.After(listens):
		// An engine that was away may give its word only now, and then nobody stops it.
		ctx, enough := context.WithCancel(ctx)
		defer enough()
		go one.busy.then(ctx, enough)
		l.stop(ctx, one)
	}
	return true
}

var errWorks = errors.New("GitHub says that it has a job")

// leave takes a runner out of GitHub, by its name when the answer with its number was
// lost. It goes on until GitHub has it no more, and no step of the runner waits for it.
func (l *Life) leave(ctx context.Context, one *led) {
	if !one.asked || one.left || l.insist(ctx, one, "take it out of GitHub", Wait, func(ctx context.Context) error {
		if err := l.Hold.wait(ctx); err != nil {
			return err
		}
		err := l.forget(ctx, one)
		l.Hold.Heard(err)
		return err
	}) {
		l.write(ctx, one, "that it left GitHub", func(ctx context.Context) error { return l.Book.Left(ctx, one.ID) })
	}
}

func (l *Life) forget(ctx context.Context, one *led) error {
	if one.Number == 0 {
		number, found, err := l.GitHub.RunnerNamed(ctx, one.Name)
		if err != nil || !found {
			return err
		}
		one.Number = number
	}
	left, err := l.GitHub.RemoveRunner(ctx, one.Number)
	if err == nil && !left {
		return errWorks
	}
	return err
}

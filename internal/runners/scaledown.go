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
	// round is how long a controller hears before it scales down a runner that is
	// registered. One with a job says so each minute, and the first word may be lost.
	round = 70 * time.Second
)

// ScaleDown ends a runner that Tally.Excess names, unless it turns out to have a job. It does
// not wait. One that stays may be named again.
func (l *Life) ScaleDown(id int64) {
	l.mu.Lock()
	one := l.led[id]
	l.mu.Unlock()
	if one == nil {
		return
	}
	select {
	case one.excess <- struct{}{}:
	default: // It is being scaled down already.
	}
}

func (l *Life) awaitScaleDown(ctx context.Context, one *led) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-one.excess:
			if one.scaledDown = l.scaledDown(ctx, one); one.scaledDown {
				return
			}
		}
	}
}

// scaledDown says whether a runner was scaled down. One with no credential has no job, so nobody is
// asked. Any other goes only when GitHub lets it go, and stays when GitHub refuses or fails. The
// word of GitHub is not enough: the runner is heard for a while more, and goes on if it says that
// it has a job.
func (l *Life) scaledDown(ctx context.Context, one *led) bool {
	githubID, dropped := one.drop()
	if dropped {
		return true
	}
	if one.hadJob() || time.Since(l.began) < round || time.Until(l.Hold.Until()) > 0 {
		return false
	}
	var absent bool
	var err error
	one.freed = time.Now()
	answered := make(chan struct{})
	go func() { // An answer may come late although nobody waits for it, and would keep the place.
		defer close(answered)
		absent, err = l.GitHub.RemoveRunner(ctx, githubID)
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
	if one.absent = absent; !absent {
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

// deregister takes a runner out of GitHub, by its name when the answer with its id was
// lost. It goes on until GitHub has no such runner, and no step of the runner waits for it.
func (l *Life) deregister(ctx context.Context, one *led) {
	if !one.asked || one.absent || l.insist(ctx, one, "take it out of GitHub", Wait, func(ctx context.Context) error {
		if err := l.Hold.wait(ctx); err != nil {
			return err
		}
		err := l.removeAtGitHub(ctx, one)
		l.Hold.Heard(err)
		return err
	}) {
		l.write(ctx, one, "that GitHub has no such runner", func(ctx context.Context) error { return l.Book.RecordRunnerAbsent(ctx, one.ID) })
	}
}

// removeAtGitHub asks GitHub once to remove a runner, which it finds by its name when the id was
// lost.
func (l *Life) removeAtGitHub(ctx context.Context, one *led) error {
	if one.GitHubID == 0 {
		githubID, found, err := l.GitHub.RunnerNamed(ctx, one.Name)
		if err != nil || !found {
			return err
		}
		one.GitHubID = githubID
	}
	absent, err := l.GitHub.RemoveRunner(ctx, one.GitHubID)
	if err == nil && !absent {
		return errWorks
	}
	return err
}

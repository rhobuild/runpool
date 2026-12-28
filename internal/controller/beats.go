// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state"
)

// renewed is how old the sign of a loop is before a newer one is written. The passes of a listener
// may be three minutes and three quarters apart, and by the time of the next one its sign has to be
// that of the last.
const renewed = time.Minute

// beats knows when each loop of the controller last ended a pass, and what failed in it. Run writes
// that to the state, where other programs read it, and Watch gives up on what stands still. Whoever
// works tells of his passes and waits for neither, so a disk that hangs holds no loop here.
type beats struct {
	store *state.Store
	log   *slog.Logger // the one that every part of the controller is given, since its lines are watched

	mu  sync.Mutex // it is held over no call to the store and over no line of the log
	all []*pulse   // in the order in which they began
}

// pulse is one who works for a loop, as the listener of each scale set does for that of the sessions,
// or what has to end soon, as a call to the state.
type pulse struct {
	of   *beats
	loop state.LoopName // whose sign has him in it, or empty
	who  string         // as a person calls him

	// These are of whoever has the lock.
	at     time.Time // when his last pass ended, or when he began if none has
	passes bool      // one has ended
	failed string    // what the last one failed with, or nothing
	since  time.Time // when the first of those that failed in a row ended, while the last one did
	ticks  int       // of Watch since his last pass
}

// newBeats takes up a store and a log. From now on each call to the store is watched, and each line of
// the log that beats has, whoever makes it.
func newBeats(store *state.Store, log *slog.Logger) *beats {
	b := &beats{store: store}
	b.log = slog.New(lines{log.Handler(), b})
	store.Watch(func() (ends func()) { return b.begins("", "a call to the state").ends })
	return b
}

// begins takes up one who works for a loop, from now until he ends. The sign of the loop is that of the
// one who is furthest behind, so whoever hangs is not hidden by the others. One with no loop is
// watched and has no sign here, as when he writes it himself.
func (b *beats) begins(loop state.LoopName, who string) *pulse {
	p := &pulse{of: b, loop: loop, who: who, at: time.Now()}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.all = append(b.all, p)
	return p
}

// counts is the runners.Shared.Passes of this controller: all who work for the pool have a part in
// the sign of the count.
func (b *beats) counts(who string) (passed func(failed error)) {
	return b.begins(state.LoopCount, who).passed
}

// passed says that a pass has ended just now, and what failed in it that no row of the state says. A
// pass that failed is one too: whoever works has not stopped. In a pass that may take minutes it is told
// after each part of it.
func (p *pulse) passed(failed error) {
	why := ""
	if failed != nil {
		why = oneLine(failed)
	}
	p.of.mu.Lock()
	defer p.of.mu.Unlock()
	now := time.Now()
	if p.failed == "" {
		p.since = now
	}
	p.at, p.passes, p.failed, p.ticks = now, true, why, 0
}

// ends is of one who works no more, as the listener of a set that was retired.
func (p *pulse) ends() {
	p.of.mu.Lock()
	defer p.of.mu.Unlock()
	p.of.all = slices.DeleteFunc(p.of.all, func(other *pulse) bool { return other == p })
}

// Run keeps the signs of life in the state until ctx ends. What the state refuses is written once it
// takes it, with the moment of the pass and not that of the writing.
func (b *beats) Run(ctx context.Context) {
	written := map[state.LoopName]state.Loop{}
	for refused := new(trouble); ; {
		if due := b.due(written); len(due) > 0 {
			err := b.write(ctx, due)
			if ctx.Err() != nil {
				return
			}
			if err == nil {
				for _, one := range due {
					written[one.Name] = one
				}
			}
			refused.tell(b.log, "the signs of life", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(again):
		}
	}
}

// due gives the signs that the state does not have as they are now. One that only has another moment
// waits until the one that is there is old, since there may be a pass each second.
//
// Each moment is counted back from the time of day as it is now, by which a reader of the state goes.
// Once somebody has set the clock, or the machine has slept, the sign that is there says another age
// than it did, and is written again.
func (b *beats) due(written map[state.LoopName]state.Loop) (due []state.Loop) {
	now := time.Now().Round(0) // Without the reading of the clock that nobody sets.
	for _, one := range b.signs(now) {
		last, is := written[one.Name]
		moved := one.LastHeartbeatAt.Sub(last.LastHeartbeatAt).Abs() >= time.Second // Less is how two clocks differ.
		old := now.Sub(last.LastHeartbeatAt).Abs() >= renewed
		if !is || one.Error != last.Error || moved && old {
			due = append(due, one)
		}
	}
	return due
}

// signs gives the sign of each loop of which a pass has ended, by the time of day.
func (b *beats) signs(now time.Time) (all []state.Loop) {
	b.mu.Lock()
	defer b.mu.Unlock()
	by := map[state.LoopName][]*pulse{}
	for _, p := range b.all {
		by[p.loop] = append(by[p.loop], p)
	}
	delete(by, "")
	for loop, who := range by {
		if !slices.ContainsFunc(who, func(p *pulse) bool { return p.passes }) {
			continue
		}
		last := slices.MinFunc(who, func(p, other *pulse) int { return p.at.Compare(other.at) })
		one := state.Loop{Name: loop, LastHeartbeatAt: now.Add(-time.Since(last.at))}
		if fail := slices.DeleteFunc(who, func(p *pulse) bool { return p.failed == "" }); len(fail) > 0 {
			first := slices.MinFunc(fail, func(p, other *pulse) int { return p.since.Compare(other.since) })
			var names, reasons []string
			for _, p := range fail {
				names, reasons = append(names, p.who), append(reasons, p.failed)
			}
			one.Error, one.ErrorSince = textOf(names, reasons), now.Add(-time.Since(first.since))
		}
		all = append(all, one)
	}
	return all
}

// textOf says what fails, and why each does. The state keeps the beginning of a long text, so when there
// are several all their names come before the first reason.
func textOf(names, reasons []string) string {
	var all []string
	for i, name := range names {
		all = append(all, name+": "+reasons[i])
	}
	text := strings.Join(all, "; ")
	if len(all) > 1 {
		text = fmt.Sprintf("%d fail (%s): %s", len(all), strings.Join(names, ", "), text)
	}
	return text
}

func (b *beats) write(ctx context.Context, due []state.Loop) error {
	return b.store.Update(ctx, func(tx *state.Tx) error {
		for _, one := range due {
			if err := tx.RecordLoop(one); err != nil {
				return err
			}
		}
		return nil
	})
}

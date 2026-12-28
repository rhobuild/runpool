// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
)

const (
	// still is how long a pass, a call to the state or a line of the log may take. Watch counts it in
	// ticks.
	still = 10 * time.Minute
	tick  = 10 * time.Second
)

// Watch gives an error once something that beats has taken up has stood still for ten minutes, and
// nothing when ctx ends. It neither logs nor writes, or it would wait with whom it watches. Whoever gets
// the error ends the process and waits for nobody, since the store too closes only once each call has ended.
//
// It counts its own ticks and no time. While a machine sleeps, or is paused, none comes, and the first
// one after it is one more. So nobody who slept with the machine is taken for one who hangs.
func (b *beats) Watch(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(tick):
		}
		if all := b.stands(); len(all) > 0 {
			return fmt.Errorf("the controller stands still: nothing has gone on for %s in %s", still, strings.Join(all, ", nor in "))
		}
	}
}

// stands counts one tick more, and says who has had too many since his last pass. Many may wait behind
// one line of the log, and are told once.
func (b *beats) stands() (all []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range b.all {
		if p.ticks++; p.ticks <= int(still/tick) { // The first of them may come just after the pass.
			continue
		}
		text := p.who
		if p.failed != "" {
			text = fmt.Sprintf("%s, whose last pass failed (%s)", p.who, p.failed)
		}
		if !slices.Contains(all, text) {
			all = append(all, text)
		}
	}
	return all
}

// lines is a log of which each line is watched for as long as it is being written. No limit ends one,
// and it may be of somebody who has no passes, as who leads a runner and waits for hours for its end.
type lines struct {
	slog.Handler
	beats *beats
}

func (l lines) Handle(ctx context.Context, r slog.Record) error {
	defer l.beats.begins("", "a line of the log").ends()
	return l.Handler.Handle(ctx, r)
}

func (l lines) WithAttrs(all []slog.Attr) slog.Handler {
	return lines{l.Handler.WithAttrs(all), l.beats}
}

func (l lines) WithGroup(name string) slog.Handler {
	return lines{l.Handler.WithGroup(name), l.beats}
}

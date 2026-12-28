// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"sync"
)

// written has the steps of a runner written down in the order in which they came about, each
// until the book takes it. Whoever adds one goes on, so a book that refuses keeps nothing of the
// runner on the machine or at GitHub. A runner adds four steps at the most, and none before it has
// a row, so no more waits here than that for each runner that the book still shows.
type written struct {
	ctx  context.Context // of the book, which outlasts that of the leading when the controller stops
	many sync.WaitGroup

	mu   sync.Mutex
	last <-chan struct{} // closed once the step that was added last is over

	// These are of the step that goes on, and of whoever waits for all of them.
	left []string // what the book does not have though the controller ends, in its order
	why  error    // of the first of them
}

// add does a step once what was added before it is over, and gives what is closed after it. An
// error leaves the step, and all that come after it.
func (w *written) add(what string, do func() error) (over <-chan struct{}) {
	w.mu.Lock()
	defer w.mu.Unlock()
	before, now := w.last, make(chan struct{})
	w.last = now
	w.many.Go(func() {
		defer close(now)
		if before != nil {
			<-before
		}
		if w.why == nil {
			w.why = do()
		}
		if w.why != nil {
			w.left = append(w.left, what)
		}
	})
	return now
}

// wait lasts until nothing goes on. Nobody adds a step any more.
func (w *written) wait() { w.many.Wait() }

// write has the book take a step of a runner, which is over once it did. When the controller stops
// the book is asked once more, since it may have been mended since the last try.
func (l *Life) write(ctx context.Context, one *led, what string, do func(context.Context) error) (over <-chan struct{}) {
	return one.written.add(what, func() error {
		if l.insist(ctx, one, "write down "+what, soon, func(ctx context.Context) error { return one.heard(do(ctx)) }) {
			l.Wake()
			return nil
		}
		var err error
		if ctx.Err() != nil {
			err = do(one.written.ctx)
		}
		if errors.Is(err, ErrOver) {
			return nil // It holds no other step.
		}
		return err
	})
}

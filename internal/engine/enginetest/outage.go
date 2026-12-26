// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"context"
	"sync"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// Down takes the engine away, by an order or killed. What is being asked ends
// with ErrUnavailable, and so does what is asked before up. Where Facts say that
// the containers do not outlive it they are stopped, each with its own time: by
// an engine that was told to end before it goes, and by one that was killed when
// it comes back. Where the system holds the socket of the engine a call gets no
// refusal and waits: that is Never for Everything.
func (e *Engine) Down(killed bool) (up func()) {
	e.mu.Lock()
	e.leave(engine.ErrUnavailable)
	e.mu.Unlock()
	if !killed && !e.facts.Outlives {
		e.stopAll()
	}
	return sync.OnceFunc(func() {
		if killed && !e.facts.Outlives {
			e.stopAll()
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		e.here, e.leave = context.WithCancelCause(e.life)
	})
}

// stopAll stops what runs, all at once, and waits for it.
func (e *Engine) stopAll() {
	e.mu.Lock()
	var running []*container
	for _, o := range e.objects {
		if o.container != nil && o.container.state.Running {
			running = append(running, o.container)
		}
	}
	e.mu.Unlock()
	for _, c := range running {
		e.stop(c)
	}
	for _, c := range running {
		<-c.done
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"time"
)

const (
	// each is how long after one look for the runners that nobody leads the next one comes.
	each = time.Minute
	// finds is how long the machine has to say what it has.
	finds = 30 * time.Second
)

// Crew is whom one controller leads, over all the scale sets of its machine.
type Crew struct {
	mu  sync.Mutex
	led map[string]bool // by the name of the runner
}

// Add writes the row of a new runner, which Start leads next. It is led since before its
// row is there, or a Keeper that found the row in between would take the runner away.
func (c *Crew) Add(name string, write func() (Runner, error)) (Runner, error) {
	c.claim(name)
	r, err := write()
	if err != nil {
		c.release(name) // The row may be there all the same, and then a Keeper closes it.
	}
	return r, err
}

// claim says whether a runner had nobody who leads it. From now on it has.
func (c *Crew) claim(name string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.led[name] {
		return false
	}
	if c.led == nil {
		c.led = map[string]bool{}
	}
	c.led[name] = true
	return true
}

func (c *Crew) release(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.led, name)
}

func (c *Crew) names() map[string]bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return maps.Clone(c.led)
}

// Keeper finds what nobody leads, on one machine: the runners of an earlier controller, and
// what an engine made of a runner after that one was gone. It also tells whoever leads a
// runner that GitHub completed its job, which only the row says.
type Keeper struct {
	Book    Book
	Machine Machine
	Crew    *Crew
	// Life leads the runners of a scale set, by the row of the set. It is nil when this
	// controller has none for it.
	Life func(scaleSetID int64) *Life
	Log  *slog.Logger
}

// Keep looks at once, each minute, and sooner after a look that failed. It comes back once
// the context ended and nobody whom it found is led any more.
func (k *Keeper) Keep(ctx context.Context) {
	var found sync.WaitGroup
	defer found.Wait()
	for told := ""; ; {
		wait, now := each, ""
		if err := k.look(ctx, &found); err != nil {
			wait, now = again, err.Error()
		}
		if ctx.Err() != nil {
			return
		}
		if now != "" && now != told {
			k.Log.Warn("the look for runners that nobody leads failed", "error", now)
		}
		if told = now; rest(ctx, wait) != nil {
			return
		}
	}
}

// look gives each runner that it finds to the Life of its set, and removes what is of none.
// It does nothing when the machine or the book does not say all that it has.
func (k *Keeper) look(ctx context.Context, found *sync.WaitGroup) error {
	// The rows are read last. A runner has its row before the machine has anything of it, so
	// what was found of one that began meanwhile has it. And it has its leader until its last
	// step is written, so a row that is still open had nobody, or has one that Lead sees.
	soon, enough := context.WithTimeout(ctx, finds)
	defer enough()
	there, err := k.Machine.Owned(soon)
	if err != nil {
		return fmt.Errorf("ask the machine what it has: %w", err)
	}
	led := k.Crew.names()
	rows, err := k.Book.Runners(ctx)
	if err != nil {
		return fmt.Errorf("read the runners: %w", err)
	}
	for _, r := range rows {
		if life := k.Life(r.ScaleSetID); life != nil && !r.AbsentFromAssignedJobsSince.IsZero() {
			life.completed(r.ID, r.AbsentFromAssignedJobsSince)
		}
	}
	lead, remove := join(rows, there, led)
	var failed []error
	for _, r := range lead {
		life := k.Life(r.ScaleSetID)
		if life == nil {
			failed = append(failed, fmt.Errorf("nobody leads the scale set of %s", r.Name))
			continue
		}
		found.Go(func() { life.Lead(ctx, r) })
	}
	for _, name := range remove {
		if err := k.remove(ctx, name); err != nil {
			failed = append(failed, fmt.Errorf("remove what is left of %s: %w", name, err))
		}
	}
	return errors.Join(failed...)
}

func (k *Keeper) remove(ctx context.Context, name string) error {
	ctx, enough := context.WithTimeout(ctx, removes)
	defer enough()
	return k.Machine.Remove(ctx, name)
}

// join holds the rows against the runners of which the machine has something, and gives the
// rows to lead and the names to remove. What the machine has of a runner says nothing of its
// row: whoever leads it asks again, since the runner may have finished, or come, after the list.
func join(rows []Runner, there []string, led map[string]bool) (lead []Runner, remove []string) {
	states := map[string]State{}
	for _, r := range rows {
		states[r.Name] = r.State
		if !led[r.Name] && (r.State != Removed || r.AbsentAtGitHubSince.IsZero()) {
			lead = append(lead, r)
		}
	}
	for _, name := range there {
		// Whoever leads one that is removed waits for GitHub alone.
		if state, known := states[name]; state == Removed || !known && !led[name] {
			remove = append(remove, name)
		}
	}
	return lead, remove
}

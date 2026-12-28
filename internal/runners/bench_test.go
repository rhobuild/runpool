// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// bench is a machine whose scale sets a pool runs, with all its parts in memory.
type bench struct {
	*testing.T
	*Pool
	book   *memory
	engine *engine
	hub    *hub
	ctx    context.Context    // of the controller
	ends   context.CancelFunc // and its end
	quits  chan struct{}      // closed when the pool is to stop
	over   chan error         // what Run gave
	many   sync.WaitGroup     // whoever listens

	logs sync.Mutex
	log  bytes.Buffer
}

// play makes a machine with places of one core, in a bubble of its own.
func play(t *testing.T, places int64, body func(b *bench)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		b := &bench{T: t, hub: &hub{sets: map[int64]*remote{}, runners: map[string]*connected{}}}
		b.book = &memory{added: b.hub.starts, rows: map[int64]*Runner{}, said: map[int64]Number{}, stood: map[int64]Standing{}, ends: map[string]int{}, fails: map[string]error{}, after: map[string]func(){}}
		b.engine = &engine{hub: b.hub, ctx: t.Context(), boots: boot, there: map[string]*container{}}
		b.pass(tick * 7 / 10) // Or each moment here would be one that the book can hold.
		b.begin(places)
		defer func() { // Or the bubble of a test that failed would never end.
			if b.ends != nil {
				b.stop()
			}
		}()
		body(b)
	})
}

// begin makes the pool of a controller. The machine has one core more, which is its reserve.
func (b *bench) begin(places int64) {
	b.Pool = NewPool(Shared{Book: b.book, Machine: b.engine, Whole: Resources{(places + 1) * 1e9, 1 << 50, 0}, Reserve: Resources{NanoCPUs: 1e9},
		Instance: "b7f3c1d2", Passes: func(string) func(error) { return func(error) {} }, Log: slog.New(slog.NewTextHandler(b, nil))})
	b.Admit(true)
}

// set has the pool serve a scale set, whose runners take so many cores.
func (b *bench) set(id, size int64) *remote {
	b.Helper()
	r := b.hub.make(id, size)
	if err := b.serve(r); err != nil {
		b.Fatal(err)
	}
	return r
}

func (b *bench) serve(r *remote) error { return b.Serve(b.served(r)) }

// served is a set as its row and the configuration have it.
func (b *bench) served(r *remote) Served {
	b.book.mu.Lock()
	said := b.book.said[r.set]
	b.book.mu.Unlock()
	return Served{ScaleSetID: r.set, Profile: "runpool", Size: r.size, GitHub: r.access, Lasts: 8 * time.Hour, Said: said, Last: b.book.stands(r.set)}
}

// again serves a set that the pool may have closed, as whoever knows of its row neither the number
// nor the failures.
func (b *bench) again(r *remote) error {
	s := b.served(r)
	s.Said, s.Last = Number{}, Standing{}
	return b.Serve(s)
}

// run starts the controller, with whoever listens to each of its sets.
func (b *bench) run() {
	b.ctx, b.ends = context.WithCancel(b.Context())
	b.quits, b.over = make(chan struct{}), make(chan error, 1)
	for _, r := range b.hub.sets {
		b.listen(b.ctx, r)
	}
	pool, ctx := b.Pool, b.ctx
	go func() { b.over <- pool.Run(ctx, b.quits) }()
	b.pass(0)
}

// retire has the pool serve a set no more. GitHub has it until it has none of its
// runners.
func (b *bench) retire(r *remote) {
	b.Helper()
	b.Close(r.set)
	b.pass(3 * time.Hour)
	if !b.Close(r.set) {
		b.Errorf("the set %d is not over, and the book has %+v", r.set, b.open())
	}
	r.end()
	b.hub.is(func() { delete(b.hub.sets, r.set) })
}

// listen stands for the loop that polls GitHub. What a message says is written down a moment after
// its number was told, and so is the number of an opening, but for none.
func (b *bench) listen(ctx context.Context, r *remote) {
	ctx, r.end = context.WithCancel(ctx)
	pool := b.Pool
	b.many.Go(func() {
		assigned, works := r.opening()
		if works {
			pool.Heard(r.set, assigned, true)
			if assigned > 0 {
				<-time.After(50 * time.Millisecond)
				b.book.heard(r.set, assigned, nil)
			}
		}
		for ctx.Err() == nil {
			room, changed := pool.Room(r.set)
			if _, works = r.opening(); works {
				if n, completed, came := r.poll(room); came {
					pool.Heard(r.set, n, false)
					<-time.After(50 * time.Millisecond)
					b.book.heard(r.set, n, completed)
				}
			}
			pool.Session(r.set, works)
			select {
			case <-ctx.Done():
			case <-changed:
				<-time.After(r.hears)
			case <-r.news:
			case <-time.After(50 * time.Second):
			}
		}
	})
}

// stop ends the controller in order, which gives no error, and nothing else. Then nobody leads a
// runner.
func (b *bench) stop() {
	b.Helper()
	close(b.quits)
	if err := <-b.over; err != nil {
		b.Errorf("the pool ended with %v", err)
	}
	b.ends()
	b.many.Wait()
	if led := b.crew.names(); len(led) != 0 {
		b.Errorf("the pool is over, and somebody leads %v", led)
	}
	for _, s := range b.sets {
		if n := len(s.life.led); n != 0 {
			b.Errorf("the pool is over, and the set %d leads %d runners", s.ScaleSetID, n)
		}
	}
	if n := len(b.probes.led); n != 0 {
		b.Errorf("the pool is over, and %d runners of no set are led", n)
	}
	b.ends = nil
}

// restart ends the controller and starts another one after a while.
func (b *bench) restart(places int64, away time.Duration) {
	b.Helper()
	b.stop()
	b.pass(away)
	b.start(places)
}

// start begins one more controller, for the sets that GitHub has.
func (b *bench) start(places int64) {
	b.Helper()
	b.begin(places)
	for _, r := range b.hub.sets {
		if err := b.serve(r); err != nil {
			b.Error(err)
		}
	}
	b.run()
}

// pass lets the clock of the bubble go on, with all that is to happen meanwhile.
func (b *bench) pass(d time.Duration) {
	<-time.After(d)
	synctest.Wait()
}

// queue adds a job of a set at GitHub.
func (b *bench) queue(r *remote, lasts time.Duration) *task { return b.queues(r, 1, lasts)[0] }

// queues adds so many jobs at once. One after the other, whoever listens may hear of some alone, and
// their runners would start before the rest.
func (b *bench) queues(r *remote, n int64, lasts time.Duration) (all []*task) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for range n {
		all = append(all, &task{set: r, lasts: lasts, queued: time.Now()})
	}
	r.queue = append(r.queue, all...)
	r.move()
	return all
}

// open are the runners that are not over, as the book has them.
func (b *bench) open() []Runner {
	all, err := b.book.Runners(b.Context())
	if err != nil {
		b.Fatal(err)
	}
	slices.SortFunc(all, func(x, y Runner) int { return int(x.ID - y.ID) })
	return all
}

func (b *bench) Write(p []byte) (int, error) {
	b.logs.Lock()
	defer b.logs.Unlock()
	return b.log.Write(p)
}

func (b *bench) logged() string {
	b.logs.Lock()
	defer b.logs.Unlock()
	return strings.TrimSpace(b.log.String())
}

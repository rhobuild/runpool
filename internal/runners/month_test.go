// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"math/rand/v2"
	"runtime"
	"testing"
	"time"
)

// TestAMonth: each day a set comes and another one retires, with jobs all the time. Each job
// runs, and at the end nothing is left of the runners and of the sets that were there.
func TestAMonth(t *testing.T) {
	const days = 30
	draw := rand.New(rand.NewPCG(30, 1))
	play(t, 4, func(b *bench) {
		var all []*remote
		add := func(id int64) *remote {
			r := b.set(id, 1<<draw.IntN(3))
			all = append(all, r)
			return r
		}
		add(1)
		add(2)
		b.run()
		add(3)
		b.listen(b.ctx, all[2])
		queued, done := 0, 0
		goroutines, heap := 0, uint64(0)
		for day := range days {
			for range 40 {
				b.queue(all[draw.IntN(len(all))], time.Duration(1+draw.IntN(40))*time.Minute)
				queued++
				b.pass(time.Duration(draw.IntN(40)) * time.Minute)
			}
			b.pass(8 * time.Hour)
			old := all[0]
			all = all[1:]
			b.retire(old)
			if done += old.done; old.lost > 0 {
				t.Errorf("day %d: %d jobs of the set that retired never ran", day, old.lost)
			}
			b.listen(b.ctx, add(int64(day+4)))
			b.pass(time.Minute)
			runtime.GC()
			var now runtime.MemStats
			if runtime.ReadMemStats(&now); day == 2 {
				goroutines, heap = runtime.NumGoroutine(), now.HeapAlloc
			}
			if day == days-1 && (runtime.NumGoroutine() > goroutines || now.HeapAlloc > heap+1<<20) {
				t.Errorf("%d goroutines and %d bytes are there, and %d and %d were after three days",
					runtime.NumGoroutine(), now.HeapAlloc, goroutines, heap)
			}
		}
		for _, r := range all {
			done += r.done
		}
		if done != queued || len(b.open()) != 0 || b.logged() != "" {
			t.Errorf("%d jobs of %d ran, the book has %+v, and the log has %q", done, queued, b.open(), b.logged())
		}
		if len(b.sets) != 3 || len(b.crew.led) != 0 || len(b.seats.order) > 1 {
			t.Errorf("the pool serves %d sets, leads %v and has the seats %v", len(b.sets), b.crew.led, b.seats.order)
		}
	})
}

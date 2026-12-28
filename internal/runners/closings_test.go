// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"maps"
	"math/rand/v2"
	"testing"
	"time"
)

// TestSetsThatCloseAndServeAgain in any order, also twice, or between two passes, and while jobs
// come, runners do not start, and one controller follows another with each set closed. Nobody starts
// in a closed set, which has no room, and one that is over has no runner. In the end no job waits:
// each ran, but for next to none that found no runner so often that GitHub ended it.
func TestSetsThatCloseAndServeAgain(t *testing.T) {
	jobs, lost := 0, 0
	for seed := range uint64(16) {
		draw := rand.New(rand.NewPCG(seed, 8))
		places := 1 + draw.Int64N(4)
		play(t, places, func(b *bench) {
			// A set in closes was closed last, and one in closed also before the pool rested: a runner
			// may be on its way to the book as its set closes.
			closes, closed := map[int64]bool{}, map[int64]bool{}
			tell := func(of *remote, close bool) {
				s := b.served(of)
				b.book.mu.Lock()
				closes[of.set], closed[of.set] = close, close && closed[of.set]
				b.book.mu.Unlock()
				if s.Closed = close; b.Serve(s) != nil {
					t.Error("a profile does not fit")
				}
			}
			rest := func() {
				b.pass(0)
				b.book.mu.Lock()
				defer b.book.mu.Unlock()
				maps.Copy(closed, closes)
			}
			added := b.book.added
			b.book.added = func(set int64) {
				if added(set); closed[set] {
					t.Errorf("seed %d: a runner started in the set %d, which is closed", seed, set)
				}
			}
			var all []*remote
			for id := range int64(3) {
				all = append(all, b.set(id+1, 1+draw.Int64N(places)))
			}
			b.run()
			var queued []*task
			for range 80 {
				of := all[draw.IntN(len(all))]
				switch what := draw.IntN(12); {
				case what < 5:
					queued = append(queued, b.queue(of, time.Duration(1+draw.IntN(1200))*time.Second))
				case what < 7:
					tell(of, true)
				case what < 9:
					tell(of, false)
				case what == 9:
					was := closes[of.set]
					tell(of, !was)
					tell(of, was)
				case what == 10:
					b.hub.is(func() { b.engine.broken = draw.Int64N(4) })
				default:
					b.stop()
					b.pass(time.Duration(draw.IntN(120)) * time.Second)
					b.begin(places)
					for _, r := range all {
						tell(r, true)
					}
					rest()
					b.run()
				}
				rest()
				b.pass(time.Duration(draw.IntN(3)*draw.IntN(200)) * time.Second)
				for id := range closed {
					if !closed[id] {
						continue
					}
					room, _ := b.Room(id)
					over := b.Close(id)
					for _, r := range b.open() {
						left := r.ScaleSetID == id && (r.State != Removed || r.AbsentAtGitHubSince.IsZero())
						if over = over && !left; left && b.Close(id) {
							t.Errorf("seed %d: the set %d is over, and the book has %+v", seed, id, r)
						}
					}
					if room != 0 {
						t.Errorf("seed %d: the set %d is closed, and has room for %d jobs", seed, id, room)
					}
				}
			}
			b.hub.is(func() { b.engine.broken = 0 })
			for _, r := range all {
				tell(r, false)
			}
			b.pass(48 * time.Hour)
			for _, j := range queued {
				if jobs++; j.strikes == strikes {
					lost++
				} else if j.over.IsZero() {
					t.Errorf("seed %d: a job of the set %d is %s, and went back %d times", seed, j.set.set, j, j.strikes)
				}
			}
			if n := len(b.engine.there); n != 0 {
				t.Errorf("seed %d: the machine has %d runners", seed, n)
			}
		})
	}
	if t.Logf("of %d jobs GitHub ended %d", jobs, lost); lost*50 > jobs {
		t.Errorf("GitHub ended %d jobs of %d, and one in fifty is the most", lost, jobs)
	}
}

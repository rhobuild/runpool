// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// refuses has the book take nothing, or everything again, while it still says what it has.
func (b *bench) refuses(err error) {
	for _, call := range []string{"add", "provisioned", "registered", "started", "failed", "busy", "finished", "removed", "absent", "uncounted", "assigned"} {
		b.book.breaks(call, err)
	}
}

// TestNoJobIsLostToABookThatTakesNothing: a runner finishes, its row goes on as that of one with a
// job, and GitHub gives the set the next job. That one goes back once at the most, since GitHub is
// taken to end a job that does so three times, and it runs as soon as the book takes a row.
func TestNoJobIsLostToABookThatTakesNothing(t *testing.T) {
	for name, down := range map[string]time.Duration{"for a minute": time.Minute, "for half an hour": 30 * time.Minute, "for a day": 24 * time.Hour} {
		t.Run(name, func(t *testing.T) {
			play(t, 2, func(b *bench) {
				of := b.set(1, 1)
				of.silent = true // The book would not take that GitHub completed the job.
				b.run()
				first := b.queue(of, 5*time.Minute)
				b.pass(2 * time.Minute)
				b.refuses(errDisk)
				b.pass(4 * time.Minute)
				next := b.queue(of, time.Minute)
				b.pass(down)
				if n := len(b.engine.there); first.over.IsZero() || n != 0 {
					t.Errorf("the job is %s, and the machine has %d runners", first, n)
				}
				b.runsOnceMended(next, 1)
			})
		})
	}
}

// runsOnceMended judges a job that waited for a book that took nothing. It went back once for each
// controller at the most, since that is how one learns that the book takes no row.
func (b *bench) runsOnceMended(j *task, controllers int) {
	b.Helper()
	if j.strikes > controllers {
		b.Errorf("the job went back %d times", j.strikes)
	}
	b.refuses(nil)
	mended := time.Now()
	b.pass(time.Hour)
	if waited := j.began.Sub(mended); j.over.IsZero() || waited > again+b.engine.boots {
		b.Errorf("the job is %s, and began %s after the book took a row again", j, waited)
	}
}

// TestARunnerThatIsOverHidesNoJob from a book that takes nothing, however it ended, and also while
// the machine still has something of it, or after a restart.
func TestARunnerThatIsOverHidesNoJob(t *testing.T) {
	const places = 3 // With none left, a set announces no room for its job.
	begins := func(b *bench) time.Duration { return b.engine.boots + time.Second }
	for name, ends := range map[string]func(b *bench, of *remote) (waits *task){
		"it does not start": func(b *bench, of *remote) *task {
			b.hub.is(func() { b.engine.broken = of.set })
			j := b.queue(of, time.Minute)
			b.pass(time.Second)
			b.refuses(errDisk)
			b.pass(begins(b))
			b.hub.is(func() { b.engine.broken = 0 })
			return j
		},
		"it gets no credential": func(b *bench, of *remote) *task {
			j := b.queue(of, time.Minute)
			b.pass(time.Second)
			b.refuses(errDisk)
			return j
		},
		"nobody sees its end": func(b *bench, of *remote) *task {
			b.queue(of, time.Minute)
			b.pass(begins(b))
			b.refuses(errDisk)
			b.stop()
			b.pass(2 * time.Minute)
			b.hub.is(func() { clear(b.engine.there) })
			b.start(places)
			return b.queue(of, time.Minute)
		},
		"the machine keeps it": func(b *bench, of *remote) *task {
			b.queue(of, time.Minute)
			b.pass(begins(b))
			b.refuses(errDisk)
			b.hub.is(func() { b.engine.stuck = b.open()[0].Name })
			b.pass(3 * time.Minute)
			return b.queue(of, time.Minute)
		},
	} {
		for _, boots := range []time.Duration{boot, 30 * time.Second} {
			for _, restarts := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/%t", name, boots, restarts), func(t *testing.T) {
					play(t, places, func(b *bench) {
						of := b.set(1, 1)
						of.silent, b.engine.boots = true, boots
						b.run()
						j := ends(b, of)
						b.pass(10 * time.Minute)
						controllers := 1
						if restarts {
							b.restart(places, time.Second)
							controllers++
						}
						b.pass(20 * time.Minute)
						b.runsOnceMended(j, controllers)
					})
				})
			}
		}
	}
}

// TestARunnerWhoseEndIsJustWrittenTakesNoPlace: the book takes the end of one as a pass has read the
// rows, in which it is still alive. The next one, on which the job waits, would be one too many.
func TestARunnerWhoseEndIsJustWrittenTakesNoPlace(t *testing.T) {
	play(t, 3, func(b *bench) { // The third place is for a runner that nobody needs.
		of := b.set(1, 1)
		b.engine.broken = of.set
		b.book.breaks("finished", errDisk)
		b.run()
		job := b.queue(of, time.Minute)
		b.pass(boot + tick)
		b.hub.is(func() { b.engine.broken = 0 })
		b.pass(Wait(1)) // The set starts another one, whose boot goes on.
		var once sync.Once
		b.book.mu.Lock()
		b.book.after["runners"] = func() {
			once.Do(func() {
				b.book.breaks("finished", nil)
				<-time.After(again)
			})
		}
		b.book.mu.Unlock()
		b.wake()
		b.pass(2 * time.Minute)
		if job.over.IsZero() || b.book.last != 2 {
			t.Errorf("the job is %s, and %d runners were started", job, b.book.last)
		}
	})
}

// TestARunnerThatWaitedInVainMakesNoRoom beside the place that its row still has: the set would have
// two jobs for one place.
func TestARunnerThatWaitedInVainMakesNoRoom(t *testing.T) {
	play(t, 2, func(b *bench) {
		b.run()
		b.set(1, 1) // Nobody listens to it, and its job never comes.
		b.Heard(1, 1, false)
		b.pass(boot + time.Second)
		b.refuses(errDisk)
		b.pass(2 * idleLimit)
		if room, _ := b.Room(1); room != 1 || len(b.engine.there) != 0 || b.open()[0].State != Registered {
			t.Errorf("there is room for %d jobs, the machine has %d runners, and the book has %+v", room, len(b.engine.there), b.open())
		}
	})
}

// TestWhatIsKnownOfARunnerIsWhatItsRowWillSay, or the count would have another answer once the book
// takes its end.
func TestWhatIsKnownOfARunnerIsWhatItsRowWillSay(t *testing.T) {
	for name, tc := range map[string]struct {
		broken int64
		busy   error
	}{
		"it had a job":                       {},
		"it had a job that the book refused": {busy: errDisk},
		"it does not start":                  {broken: 1},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, 1, func(b *bench) {
				of := b.set(1, 1)
				of.silent, b.engine.broken = true, tc.broken
				b.book.breaks("busy", tc.busy)
				b.run()
				b.pass(tick / 3) // Its row has whole milliseconds.
				b.queue(of, 10*time.Second)
				b.pass(boot / 2)
				b.book.breaks("finished", errDisk)
				b.hub.is(func() { of.away = true })
				if tc.broken != 0 { // Or its row would be over.
					b.book.breaks("absent", errDisk)
				}
				b.pass(30 * time.Second)
				known := b.led()[1].known(b.open()[0])
				b.book.breaks("busy", nil)
				b.book.breaks("finished", nil)
				b.pass(again)
				row := b.open()[0]
				if known.State != Finished || !known.FinishedAt.Equal(row.FinishedAt) || !known.AbsentFromAssignedJobsSince.Equal(row.AbsentFromAssignedJobsSince) {
					t.Errorf("it is known as %+v, and its row says %+v", known, row)
				}
				if known = b.led()[1].known(row); known != row {
					t.Errorf("once its row says it, it is known as %+v, and its row says %+v", known, row)
				}
			})
		})
	}
}

// TestAnEndThatIsNotWrittenIsNotRecordedAsUncounted: the book has no such runner to record it of, and
// would be asked again at each look.
func TestAnEndThatIsNotWrittenIsNotRecordedAsUncounted(t *testing.T) {
	play(t, 2, func(b *bench) {
		of := b.set(1, 1)
		of.silent = true
		b.run()
		b.queue(of, time.Minute)
		b.book.breaks("finished", errDisk)
		b.pass(2 * time.Minute)
		var asked []string
		b.book.keepsIn(&asked, "uncounted")
		b.queue(of, time.Hour) // It brings a number that is newer than the end.
		b.pass(10 * time.Minute)
		if len(asked) != 0 {
			t.Errorf("it is asked %d times", len(asked))
		}
		b.book.breaks("finished", nil)
		b.pass(time.Minute)
		if len(asked) != 1 {
			t.Errorf("once it has the end it is asked %d times", len(asked))
		}
	})
}

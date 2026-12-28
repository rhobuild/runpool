// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// TestAClosedSetServesAgain: meanwhile its runner goes on with its job, no other one starts, and
// the places are for the others.
func TestAClosedSetServesAgain(t *testing.T) {
	play(t, 2, func(b *bench) {
		of, other := b.set(1, 1), b.set(2, 1)
		b.run()
		j := b.queue(of, time.Hour)
		b.pass(time.Minute)
		for range 2 { // It may be told twice.
			if b.Close(1) {
				t.Error("it is over, and its runner has a job")
			}
			b.pass(time.Second)
		}
		next, runs := b.queue(of, time.Minute), b.queue(other, time.Minute)
		b.pass(30 * time.Minute)
		if room, _ := b.Room(1); room != 0 || b.Close(1) || runs.over.Sub(runs.queued) != boot+time.Minute {
			t.Errorf("it has room for %d jobs, and that of the other set is %s", room, runs)
		}
		b.pass(time.Hour)
		if !b.Close(1) || j.over.Sub(j.began) != time.Hour || next.back != nil {
			t.Errorf("it is over: %t. Its jobs are %s and %s", b.Close(1), j, next)
		}
		served := time.Now()
		if err := b.again(of); err != nil {
			t.Error(err)
		}
		b.pass(10 * time.Minute)
		if next.over.Sub(served) != boot+time.Minute || next.strikes != 0 || b.logged() != "" {
			t.Errorf("once it serves again its job is %s, and the log has %q", next, b.logged())
		}
	})
}

// TestAClosedSetHasNoRoomAtOnce, or GitHub would give it one more job before the next pass. It is
// not over before one has looked.
func TestAClosedSetHasNoRoomAtOnce(t *testing.T) {
	play(t, 1, func(b *bench) {
		b.book.after["runners"] = func() { <-time.After(tick) } // So no pass ends before the clock goes on.
		of := b.set(1, 1)
		b.run()
		b.pass(time.Minute)
		for name, closes := range map[string]func(){
			"by Close": func() { b.Close(1) },
			"by Serve": func() {
				s := b.served(of)
				if s.Closed = true; b.Serve(s) != nil {
					t.Error("its profile does not fit")
				}
			},
		} {
			room, changed := b.Room(1)
			if room != 1 {
				t.Fatalf("it has room for %d jobs; want 1", room)
			}
			closes()
			select {
			case <-changed:
			default:
				t.Errorf("%s nobody is told that it has another room", name)
			}
			if room, _ = b.Room(1); room != 0 {
				t.Errorf("%s it has room for %d jobs", name, room)
			}
			if b.Close(1) {
				t.Errorf("%s it is over, and nobody has looked since it was closed", name)
			}
			b.pass(time.Second)
			if !b.Close(1) || b.again(of) != nil {
				t.Errorf("%s it is not over, and has no runner", name)
			}
			b.pass(time.Second)
		}
		if !b.Close(99) {
			t.Error("a set that the pool never had is not over")
		}
	})
}

// TestWhoWaitsForAJobAsItsSetCloses ends when none comes. One that GitHub gave the set before it
// heard that there is no room is not lost, and does not go back.
func TestWhoWaitsForAJobAsItsSetCloses(t *testing.T) {
	const jobs = time.Hour
	for name, tc := range map[string]struct {
		waits time.Duration // for its runner, when the set closes
		comes bool          // another job, just then
		ends  time.Duration // when the set is over, from then on
	}{
		"its runner is being made":  {boot / 2, false, boot + jobs},
		"it went, and another came": {boot + 30*time.Second, true, jobs + time.Minute},
		"it went, and none came":    {boot + 30*time.Second, false, idleLimit - 30*time.Second + listens + tick},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, 2, func(b *bench) {
				of := b.set(1, 1)
				of.hears = tick // So the job that comes as the set closes is given before there is no room.
				b.run()
				b.pass(3 * time.Minute) // A controller scales down nobody as it begins.
				j := b.queue(of, jobs)
				if tc.waits > boot {
					b.pass(boot / 2)
					b.hub.is(func() { // It goes, and no message says it.
						j.back.Stop()
						of.here = nil
					})
				}
				b.pass(tc.waits - time.Since(j.queued))
				b.Close(1)
				if tc.comes {
					j = b.queue(of, jobs)
				}
				b.pass(tc.ends)
				if ran := j.over.Sub(j.began) == jobs; ran != (tc.ends > jobs) || j.strikes != 0 {
					t.Errorf("the job is %s, and went back %d times", j, j.strikes)
				}
				if !b.Close(1) || b.book.started() != 1 {
					t.Errorf("%d runners were started, and the book has %+v", b.book.started(), b.open())
				}
			})
		})
	}
}

// TestAProbeOfAClosedSet goes on to its end and is the last one until the set serves again, for a job
// that came to it before. Then the next start is a probe, when its time comes.
func TestAProbeOfAClosedSet(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.engine.broken = 1
		b.run()
		j := b.queue(of, time.Minute)
		probes := func() (n int) {
			for _, r := range b.open() {
				if r.Purpose == Probe && r.State == Creating {
					n++
				}
			}
			return n
		}
		for probes() == 0 && t.Context().Err() == nil {
			b.pass(time.Second)
		}
		started := b.book.started()
		b.Close(1)
		b.pass(time.Second)
		if b.Close(1) || probes() != 1 {
			t.Errorf("it is over: %t. The book has %+v", b.Close(1), b.open())
		}
		b.pass(boot)
		failed := b.book.stands(1)
		b.pass(time.Hour)
		if !b.Close(1) || b.book.started() != started || failed.Failures != int(started) {
			t.Errorf("%d runners were started, %d of them before it closed, and its last starts were %+v", b.book.started(), started, failed)
		}
		b.hub.is(func() { b.engine.broken = 0 })
		if err := b.again(of); err != nil {
			t.Error(err)
		}
		b.pass(time.Second)
		if probes() != 1 {
			t.Errorf("once it serves again the book has %+v", b.open())
		}
		b.pass(5 * time.Minute)
		if j.over.IsZero() || strings.Contains(b.logged(), "counted or started") {
			t.Errorf("the job is %s, and the log has %q", j, b.logged())
		}
	})
}

// TestARetiredSetIsNotWrittenDown again and again: the pool has it for as long as it lives, and the
// book has no row for what its last runner showed.
func TestARetiredSetIsNotWrittenDown(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		b.pass(3 * time.Minute)
		j := b.queue(of, time.Minute)
		b.pass(boot / 2)
		b.hub.is(func() {
			j.back.Stop()
			of.here = nil
		})
		b.book.breaks("assigned", ErrOver)
		b.Close(1)
		b.pass(10 * time.Minute)
		asked := b.book.changes()
		b.pass(time.Hour)
		if n := b.book.changes() - asked; !b.Close(1) || n != 0 || b.logged() != "" {
			t.Errorf("the book is asked %d times in an hour, and the log has %q", n, b.logged())
		}
	})
}

// TestARetiredSetIsNotToldWhichJobsAreOver either, when the number says it only by then.
func TestARetiredSetIsNotToldWhichJobsAreOver(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		of.silent = true
		b.run()
		b.queue(of, time.Minute)
		b.pass(30 * time.Second)
		b.Close(1)
		b.book.breaks("uncounted", ErrOver)
		b.pass(5 * time.Minute)
		b.Heard(1, 0, false)
		b.pass(time.Hour)
		if !b.Close(1) || b.logged() != "" {
			t.Errorf("the book has %+v, and the log %q", b.open(), b.logged())
		}
	})
}

// TestNobodyStartsOnceItsSetIsClosed, nor once the machine is, or no runner of its size fits, while
// others are written down.
func TestNobodyStartsOnceItsSetIsClosed(t *testing.T) {
	for name, tc := range map[string]struct {
		closes, opens func(b *bench, of Served) error
	}{
		"the set": {
			func(b *bench, _ Served) error {
				if b.Close(1) {
					return errors.New("it is over, and a runner of it is being written down")
				}
				return nil
			},
			func(b *bench, of Served) error { return b.Serve(of) },
		},
		"the machine": {
			func(b *bench, _ Served) error { b.Admit(false); return nil },
			func(b *bench, _ Served) error { b.Admit(true); return nil },
		},
		"its profile left": {
			func(b *bench, of Served) error { of.Size = Resources{}; return b.Serve(of) },
			func(b *bench, of Served) error { return b.Serve(of) },
		},
		"its profile never fits": {
			func(b *bench, of Served) error {
				if of.Size = cores(9); b.Serve(of) == nil {
					return errors.New("a size that never fits is no error")
				}
				return nil
			},
			func(b *bench, of Served) error { return b.Serve(of) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, 4, func(b *bench) {
				of := b.set(1, 1)
				b.run()
				s, added := b.served(of), b.book.added
				b.book.added = func(set int64) {
					added(set)
					if err := tc.closes(b, s); err != nil {
						t.Error(err)
					}
				}
				b.queues(of, 4, time.Minute)
				b.pass(time.Minute)
				if b.book.started() != 1 {
					t.Errorf("%d runners were started", b.book.started())
				}
				b.book.mu.Lock()
				b.book.added = added
				b.book.mu.Unlock()
				if err := tc.opens(b, s); err != nil {
					t.Error(err)
				}
				b.pass(time.Hour)
				if of.done != 4 || b.book.started() != 4 {
					t.Errorf("%d jobs ran of 4, by %d runners", of.done, b.book.started())
				}
			})
		})
	}
}

// TestAClosedSetKeepsNoRoom: the job of the whole machine is here and does not fit yet, so the free
// place is kept for it until its set closes.
func TestAClosedSetKeepsNoRoom(t *testing.T) {
	play(t, 2, func(b *bench) {
		large, small := b.set(1, 2), b.set(2, 1)
		b.run()
		b.queue(small, time.Hour)
		b.pass(time.Minute)
		b.queue(large, time.Minute)
		b.pass(2 * turn)
		next := b.queue(small, time.Minute)
		b.pass(time.Minute)
		if next.back != nil || len(large.here) != 1 {
			t.Fatalf("no room is kept: %s", next)
		}
		b.Close(1)
		closed := time.Now()
		b.pass(5 * time.Minute)
		if waited := next.began.Sub(closed); next.over.IsZero() || waited > turn+boot {
			t.Errorf("the next one began %s after the set closed", waited)
		}
	})
}

// TestARunnerOfAClosedSetHoldsItsPlace until it is over, and no other set is told of room before.
func TestARunnerOfAClosedSetHoldsItsPlace(t *testing.T) {
	play(t, 1, func(b *bench) {
		of, other := b.set(1, 1), b.set(2, 1)
		b.run()
		first := b.queue(of, time.Hour)
		b.pass(time.Minute)
		b.Close(1)
		next := b.queue(other, time.Minute)
		b.pass(10 * time.Minute)
		b.hub.is(func() {
			if room, _ := b.Room(2); room != 0 || next.back != nil {
				t.Errorf("the other set has room for %d jobs, and its own is %s", room, next)
			}
		})
		b.pass(time.Hour)
		if next.over.IsZero() || next.began.Before(first.over) || b.logged() != "" {
			t.Errorf("the jobs are %s and %s, and the log has %q", first, next, b.logged())
		}
	})
}

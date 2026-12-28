// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// TestTheNextJobStarts: a job ends at GitHub two seconds before its container does, and the
// next one comes between the two. With room for both it starts before that container ends when
// GitHub told the end, and else a minute after it at the latest. With room for one it starts as
// soon as the container is gone, also when that takes a while.
func TestTheNextJobStarts(t *testing.T) {
	for name, tc := range map[string]struct {
		places int64
		silent bool
		clears time.Duration
		within time.Duration // from the end of the container
	}{
		"the_end_is_told": {2, false, 0, 0}, "it_is_not": {2, true, 0, 61 * time.Second},
		"the_machine_was_full": {1, false, 0, time.Second}, "its_container_stays": {1, false, 20 * time.Second, 21 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, tc.places, func(b *bench) {
				of := b.set(1, 1)
				of.silent, of.seen, b.engine.clears = tc.silent, 2*time.Second, tc.clears
				b.run()
				first := b.queue(of, 10*time.Minute)
				b.pass(boot + 10*time.Minute + time.Second)
				next := b.queue(of, time.Minute)
				b.pass(10 * time.Minute)
				if first.over.IsZero() || next.over.IsZero() {
					t.Fatal("a job did not run")
				}
				if late := next.began.Add(-boot).Sub(first.over.Add(of.seen)); late > tc.within {
					t.Errorf("its runner started %s after the container of the first ended, and %s is the most", late, tc.within)
				}
				if b.book.last != 2 {
					t.Errorf("%d runners were started for two jobs", b.book.last)
				}
			})
		})
	}
}

// TestACancelledJobFreesItsPlace by the next turn when GitHub can tell the set, and else when
// its runner has waited for two minutes. The number that nobody corrects starts no other one,
// nor does it for the next controller.
func TestACancelledJobFreesItsPlace(t *testing.T) {
	for name, tc := range map[string]struct {
		places int64
		within time.Duration
	}{"listening": {2, turn}, "at_zero": {1, 2*time.Minute + boot}} {
		t.Run(name, func(t *testing.T) {
			play(t, tc.places, func(b *bench) {
				of, other := b.set(1, 1), b.set(2, tc.places)
				written := 0
				b.book.after["assigned"] = func() { written++ }
				b.run()
				b.pass(3 * time.Minute) // A controller scales down nobody as it begins.
				j := b.queue(of, time.Hour)
				b.pass(4 * time.Second)
				of.cancel(j)
				b.pass(time.Second)
				waits := b.queue(other, time.Minute)
				b.pass(150 * time.Second)
				b.restart(tc.places, 0)
				b.pass(time.Hour)
				if free := waits.began.Sub(waits.queued) - boot; waits.over.IsZero() || free > tc.within {
					t.Errorf("the next job had the place after %s, and %s is the most", free, tc.within)
				}
				if b.book.last != 2 || b.book.ends[ScaledDown] != 1 || b.logged() != "" {
					t.Errorf("%d runners were started, they finished as %v, and the log has %q", b.book.last, b.book.ends, b.logged())
				}
				if name == "at_zero" && written != 1 {
					t.Errorf("the number that its runner showed was written %d times", written)
				}
			})
		})
	}
}

// TestSetsAreServedWhileThePoolCounts: a pass goes over the sets as others are added, which the race
// detector tells when nothing keeps the two apart.
func TestSetsAreServedWhileThePoolCounts(t *testing.T) {
	play(t, 1, func(b *bench) {
		b.run()
		for id := range int64(200) {
			if err := b.Serve(Served{ScaleSetID: id + 1, Profile: "runpool", Size: cores(1), GitHub: nobody}); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// TestASilentSeatGivesItsTurn after three seconds, though nothing else happens on the machine.
func TestASilentSeatGivesItsTurn(t *testing.T) {
	play(t, 2, func(b *bench) {
		busy := b.set(1, 1)
		b.set(2, 1)
		b.run()
		b.queue(busy, time.Hour)
		b.pass(time.Second) // The quiet one is asked first.
		j := b.queue(busy, time.Minute)
		b.pass(5 * time.Minute)
		if waited := j.began.Sub(j.queued); j.over.IsZero() || waited > turn+boot {
			t.Errorf("the job began after %s", waited)
		}
	})
}

// TestAJobThatComesAsARunnerFinishes has a runner once that one finished, and does not wait until
// its containers are gone: the count takes it for one that could have the job.
func TestAJobThatComesAsARunnerFinishes(t *testing.T) {
	play(t, 2, func(b *bench) {
		of := b.set(1, 1)
		b.engine.clears = 25 * time.Second
		b.run()
		b.pass(3 * time.Minute)
		j := b.queue(of, time.Minute)
		b.pass(boot / 2)
		of.cancel(j)
		b.pass(0) // Its runner is made, and is never registered.
		next := b.queue(of, time.Minute)
		b.pass(5 * time.Minute)
		if waited := next.began.Sub(next.queued); next.over.IsZero() || waited > boot/2+boot {
			t.Errorf("the job began after %s", waited)
		}
	})
}

// overtaken is a book that a message reaches before what the runners showed.
type overtaken struct {
	*memory
	by func()
}

func (o overtaken) RecordAssignedJobs(ctx context.Context, scaleSetID int64, shown Number) error {
	o.by()
	return o.memory.RecordAssignedJobs(ctx, scaleSetID, shown)
}

// TestAMessageIsNewerThanWhatARunnerShowed: it comes while that number is written, sooner or
// later, and its job has a runner. The book has the job too, for the next controller. The message
// alone says that the set has a session.
func TestAMessageIsNewerThanWhatARunnerShowed(t *testing.T) {
	for _, order := range []string{"before it", "after it"} {
		t.Run(order, func(t *testing.T) {
			play(t, 1, func(b *bench) {
				comes := func() {
					<-time.After(tick)
					b.Heard(1, 1, false)
					b.book.heard(1, 1, nil)
				}
				if order == "before it" {
					b.Book = overtaken{b.book, comes}
				} else {
					b.book.after["assigned"] = comes
				}
				b.run()
				b.set(1, 1) // Nobody listens to it, but for what comes next.
				b.Heard(1, 1, false)
				b.pass(4 * time.Minute)
				if b.book.last != 2 || b.book.said[1].AssignedJobs != 1 {
					t.Errorf("%d runners were started for two jobs, and the book has %+v; want one job", b.book.last, b.book.said[1])
				}
			})
		})
	}
}

// TestWhatARunnerShowedIsOfThatMoment, and not of when it is written: a message of its set comes
// while the pass still writes that of another set, and the book has the job for the next controller.
func TestWhatARunnerShowedIsOfThatMoment(t *testing.T) {
	play(t, 2, func(b *bench) {
		b.book.after["runners"] = func() { <-time.After(time.Second) } // So one pass finds both.
		written := 0
		b.book.after["assigned"] = func() {
			if written++; written == 1 {
				b.Heard(2, 1, false)
				b.book.heard(2, 1, nil)
				<-time.After(tick)
			}
		}
		b.run()
		for id := range int64(2) {
			b.set(id+1, 1) // Nobody listens to it.
			b.Heard(id+1, 1, false)
		}
		b.pass(150 * time.Second)
		if said := b.book.said[2]; written != 2 || said.AssignedJobs != 1 {
			t.Errorf("after %d numbers that were shown the book has %+v; want one job, and two numbers", written, said)
		}
	})
}

// TestTheEndOfAnIdleRunnerStartsNoOther, though the loop looks before whoever led it goes on.
func TestTheEndOfAnIdleRunnerStartsNoOther(t *testing.T) {
	play(t, 2, func(b *bench) {
		of := b.set(1, 1)
		b.book.after["finished"] = func() {
			b.Session(1, true)
			<-time.After(time.Second)
		}
		b.run()
		j := b.queue(of, time.Minute)
		b.pass(4 * time.Second)
		b.hub.is(func() { // The job goes, and no message says it.
			j.back.Stop()
			of.here = nil
		})
		b.pass(time.Hour)
		if b.book.last != 1 {
			t.Errorf("%d runners were started for a job that was gone", b.book.last)
		}
	})
}

// TestNoSetIsServedTwiceWhileOneWaits: the jobs of a set that always has work end together, so
// two places are free at once, and a job of each of two quiet ones comes about then.
func TestNoSetIsServedTwiceWhileOneWaits(t *testing.T) {
	for order := range uint64(100) {
		draw := rand.New(rand.NewPCG(order, 13))
		play(t, 2, func(b *bench) {
			busy, one, two := b.set(1, 1), b.set(2, 1), b.set(3, 1)
			b.run()
			b.queues(busy, 40, 5*time.Minute)
			b.pass(boot + 5*time.Minute - 10*time.Second)
			for _, of := range []*remote{one, two, one, two} {
				time.AfterFunc(time.Duration(draw.IntN(20_000))*time.Millisecond, func() { b.queue(of, 5*time.Minute) })
			}
			b.pass(4 * time.Hour)
			if b.hub.overtaken > 1 {
				t.Errorf("order %d: a set was served %d times while a job of another waited", order, b.hub.overtaken)
			}
			if busy.done != 40 || one.done != 2 || two.done != 2 {
				t.Errorf("order %d: %d, %d and %d jobs ran", order, busy.done, one.done, two.done)
			}
		})
	}
}

// TestAnIdleHourWritesNoWarning, and starts nobody, though the seat of a set that had a job is
// asked in vain. Each set may have as many jobs as fit.
func TestAnIdleHourWritesNoWarning(t *testing.T) {
	play(t, 2, func(b *bench) {
		of := b.set(1, 1)
		b.set(2, 2)
		b.run()
		b.queue(of, time.Second)
		b.pass(time.Hour)
		if err := b.serve(of); err != nil { // It is served already, and stays as it is.
			t.Error(err)
		}
		b.pass(0)
		one, _ := b.Room(1)
		two, _ := b.Room(2)
		if b.logged() != "" || b.book.last != 1 || one != 2 || two != 1 {
			t.Errorf("%d runners were started, the sets have room for %d and %d, and the log has %q", b.book.last, one, two, b.logged())
		}
	})
}

// TestAnEngineThatNeverAnswersEndsTheController ten minutes after it was first asked in vain,
// whether nobody listens there or it says nothing. The job goes on, and the next controller sees
// its end.
func TestAnEngineThatNeverAnswersEndsTheController(t *testing.T) {
	for name, silent := range map[string]error{"nobody listens": errGone, "it says nothing": context.DeadlineExceeded} {
		t.Run(name, func(t *testing.T) {
			play(t, 1, func(b *bench) {
				of := b.set(1, 1)
				b.run()
				j := b.queue(of, time.Hour)
				b.pass(5 * time.Minute)
				for _, why := range []error{errDisk, silent, nil} { // One that refuses is there.
					b.hub.is(func() { b.engine.fails, b.engine.vain = why, time.Time{} })
					b.pass(9 * time.Minute)
				}
				b.Session(1, true) // The loop does not look at the same second as whoever asks the engine.
				b.hub.is(func() { b.engine.fails, b.engine.vain = silent, time.Time{} })
				began := time.Now()
				var err error
				select {
				case err = <-b.over:
				case <-time.After(20 * time.Minute):
					t.Fatal("the pool goes on after twenty minutes")
				}
				b.over <- nil
				if waited := time.Since(b.engine.vain); waited.Round(time.Second) != 10*time.Minute || !errors.Is(err, silent) || time.Since(began) < 10*time.Minute {
					t.Errorf("the pool ended after %s, with %v", waited, err)
				}
				b.hub.is(func() { b.engine.fails = nil })
				b.restart(1, 0)
				b.pass(time.Hour)
				if j.over.Sub(j.began) != time.Hour || b.book.ends[""] != 1 || len(b.open()) != 0 {
					t.Errorf("the job ran for %s, the runners finished as %v, and the book has %+v", j.over.Sub(j.began), b.book.ends, b.open())
				}
			})
		})
	}
}

// TestAStopEndsNoJob, and the next controller takes it up where it is, also when it is over.
func TestAStopEndsNoJob(t *testing.T) {
	for name, away := range map[string]time.Duration{"while it runs": time.Minute, "once it is over": 2 * time.Hour} {
		t.Run(name, func(t *testing.T) {
			play(t, 1, func(b *bench) {
				of := b.set(1, 1)
				b.run()
				j := b.queue(of, time.Hour)
				b.pass(5 * time.Minute)
				if name := b.open()[0].Name; !strings.HasPrefix(name, "runpool-b7f3-") {
					t.Errorf("a runner of this machine is called %s", name)
				}
				b.restart(1, away)
				b.pass(2 * time.Hour)
				if j.over.Sub(j.began) != time.Hour || b.book.last != 1 || b.book.ends[""] != 1 || len(b.open()) != 0 {
					t.Errorf("the job ran for %s, %d runners were started and finished as %v, and the book has %+v",
						j.over.Sub(j.began), b.book.last, b.book.ends, b.open())
				}
			})
		})
	}
}

// TestAnOpeningThatSaysNoneHidesNoJob: the controller stops while the runner of a job is made,
// and GitHub says as the next session opens that the set has none.
func TestAnOpeningThatSaysNoneHidesNoJob(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		j := b.queue(of, time.Minute)
		b.pass(4 * time.Second)
		of.forgets = true
		b.restart(1, 0)
		b.pass(10 * time.Minute)
		if waited := j.began.Sub(j.queued); j.over.IsZero() || waited > time.Minute {
			t.Errorf("the job began after %s", waited)
		}
	})
}

// TestASetThatCannotStartStopsNobody: its job is here, and the one place goes to another set.
func TestASetThatCannotStartStopsNobody(t *testing.T) {
	const holds = 14 * time.Minute
	for name, stops := range map[string]func(of *remote){
		"its session does not work": func(of *remote) { of.down = true },
		"GitHub asks to wait":       func(of *remote) { of.limit = holds },
	} {
		t.Run(name, func(t *testing.T) {
			play(t, 1, func(b *bench) {
				of, other := b.set(1, 1), b.set(2, 1)
				b.run()
				j := b.queue(of, time.Minute)
				b.hub.is(func() { stops(of) })
				if of.down {
					b.Session(1, false)
				}
				b.pass(boot + time.Second)
				next := b.queue(other, time.Minute)
				b.pass(4 * time.Minute)
				if waited := next.began.Sub(next.queued); next.over.IsZero() || waited > 2*time.Minute {
					t.Errorf("the other job began after %s", waited)
				}
				if room, _ := b.Room(1); room != 0 {
					t.Errorf("it has room for %d jobs", room)
				}
				b.hub.is(func() { of.down = false })
				b.pass(holds)
				if j.over.IsZero() || strings.Contains(b.logged(), "GitHub") != (name == "GitHub asks to wait") {
					t.Errorf("the job is %s, and the log has %q", j, b.logged())
				}
			})
		})
	}
}

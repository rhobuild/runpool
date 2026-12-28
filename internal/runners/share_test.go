// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"strings"
	"testing"
	"time"
)

// TestAProfileThatNeverFitsIsNamed, has room for no job, and the others serve.
func TestAProfileThatNeverFitsIsNamed(t *testing.T) {
	play(t, 1, func(b *bench) {
		large := b.hub.make(9, 2)
		if err := b.serve(large); err == nil || !strings.Contains(err.Error(), "the profile runpool") {
			t.Fatalf("its error is %v", err)
		}
		of := b.set(1, 1)
		b.run()
		waits, runs := b.queue(large, time.Minute), b.queue(of, time.Minute)
		b.pass(time.Hour)
		if room, _ := b.Room(9); room != 0 || !waits.began.IsZero() || runs.over.Sub(runs.queued) != boot+time.Minute {
			t.Errorf("it has room for %d jobs, its own is %s, and the one that fits %s", room, waits, runs)
		}
	})
}

// TestNobodyStartsBesideAReserveThatIsNotKnown: a runner with no swap would fit, and how much of
// it there is beside the reserve could not be read.
func TestNobodyStartsBesideAReserveThatIsNotKnown(t *testing.T) {
	play(t, 1, func(b *bench) {
		b.Swap, b.Reserve.SwapBytes = errDisk, 1<<30
		of := b.hub.make(1, 1)
		if err := b.serve(of); err == nil || !strings.Contains(err.Error(), errDisk.Error()) {
			t.Fatalf("its error is %v", err)
		}
		b.run()
		j := b.queue(of, time.Minute)
		b.pass(time.Hour)
		if room, _ := b.Room(1); room != 0 || !j.began.IsZero() || b.book.last != 0 {
			t.Errorf("it has room for %d jobs, its own is %s, and %d runners were started", room, j, b.book.last)
		}
	})
}

// TestClosedAdmissionStartsNobodyAndEndsNoJob, and a job that came meanwhile runs once it opens.
func TestClosedAdmissionStartsNobodyAndEndsNoJob(t *testing.T) {
	play(t, 2, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		first := b.queue(of, 3*time.Hour)
		b.pass(time.Minute)
		b.Admit(false)
		b.pass(time.Second)
		next := b.queue(of, time.Minute)
		b.pass(2 * time.Hour)
		if room, _ := b.Room(1); room != 0 || b.book.last != 1 || len(b.open()) != 1 {
			t.Errorf("there is room for %d jobs, %d runners were started, and the book has %+v", room, b.book.last, b.open())
		}
		b.Admit(true)
		opened := time.Now()
		b.pass(2 * time.Hour)
		if first.over.Sub(first.began) != 3*time.Hour || next.over.IsZero() || next.began.Sub(opened) > boot {
			t.Errorf("the jobs are %s and %s", first, next)
		}
	})
}

// TestANumberThatTheBookRefusesIsWrittenLater, or the next controller would start a runner for a job
// that this one saw to be gone.
func TestANumberThatTheBookRefusesIsWrittenLater(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		b.pass(3 * time.Minute)
		j := b.queue(of, time.Minute)
		b.pass(boot / 2)
		b.hub.is(func() { // It goes, and only its runner shows it.
			j.back.Stop()
			of.here = nil
		})
		b.book.breaks("assigned", errDisk)
		b.pass(10 * time.Minute)
		if said := b.served(of).Said; said.AssignedJobs != 1 {
			t.Fatalf("the book has %+v; want the job that a message said", said)
		}
		b.book.breaks("assigned", nil)
		b.pass(2 * again)
		if said := b.served(of).Said; said.AssignedJobs != 0 {
			t.Errorf("once the book takes it again it has %+v", said)
		}
	})
}

// TestASetWhoseRunnersFailTakesNoJob until a probe worked, and starts fewer and fewer.
func TestASetWhoseRunnersFailTakesNoJob(t *testing.T) {
	play(t, 3, func(b *bench) {
		of := b.set(1, 1)
		b.engine.broken = 1
		b.run()
		b.queue(of, time.Minute)
		b.pass(2 * time.Minute)
		j := b.queue(of, time.Minute)
		b.pass(13 * time.Minute)
		if last := b.book.stands(1); last.Failures <= probes || j.back != nil {
			t.Errorf("its last starts are %+v, and GitHub gave it the job: %t", last, j.back != nil)
		}
		if b.book.last < 5 || b.book.last > 7 {
			t.Errorf("%d runners were started in a quarter of an hour", b.book.last)
		}
		b.hub.is(func() { b.engine.broken = 0 })
		b.pass(20 * time.Minute)
		if j.over.IsZero() {
			t.Errorf("the job is %s", j)
		}
	})
}

// TestAProbeHasItsTurnOnAFullMachine: a set whose runners do not start needs one that does
// before it has a job. The other set never lets both places be free at once.
func TestAProbeHasItsTurnOnAFullMachine(t *testing.T) {
	play(t, 2, func(b *bench) {
		of, busy := b.set(1, 2), b.set(2, 1)
		b.engine.broken = 1
		b.run()
		j := b.queue(of, time.Minute)
		b.pass(3 * time.Minute)
		b.queue(busy, 5*time.Minute)
		b.queues(busy, 60, 10*time.Minute)
		b.hub.is(func() { b.engine.broken = 0 })
		b.pass(2 * time.Hour)
		if j.over.IsZero() || of.lost > 0 || b.book.stands(1).Failures > 0 {
			t.Errorf("the job is %s, and the last starts of its set %+v", j, b.book.stands(1))
		}
		if busy.done < 10 {
			t.Errorf("only %d jobs of the other set ran", busy.done)
		}
	})
}

// TestABookThatFailsStartsNobody: what it could not write is written once it can, and is told
// once. The job is not spent meanwhile.
func TestABookThatFailsStartsNobody(t *testing.T) {
	for _, call := range []string{"runners", "add", "uncounted"} {
		t.Run(call, func(t *testing.T) {
			play(t, 1, func(b *bench) {
				of := b.set(1, 1)
				of.silent = true
				b.run()
				b.queue(of, time.Minute)
				b.pass(90 * time.Second)
				b.hub.is(func() { of.silent = false })
				b.book.breaks(call, errDisk)
				j := b.queue(of, time.Minute)
				b.pass(3 * time.Minute)
				if room, _ := b.Room(1); call == "runners" && room != 0 {
					t.Errorf("there is room for %d jobs", room)
				}
				mended := time.Now()
				b.book.breaks(call, nil)
				b.pass(10 * time.Minute)
				if j.over.IsZero() || j.began.Sub(mended) > again+boot || len(b.open()) != 0 || of.done != 2 {
					t.Errorf("the job is %s, and the book has %+v", j, b.open())
				}
				if n := strings.Count(b.logged(), "could not all be counted or started"); n != 1 {
					t.Errorf("it was told %d times: %s", n, b.logged())
				}
			})
		})
	}
}

// TestABookThatTakesNoRowSpendsNoJob, for as long as that lasts: GitHub is taken to end a job that
// went back three times. The set has room for none, and each runs once there are rows.
func TestABookThatTakesNoRowSpendsNoJob(t *testing.T) {
	play(t, 4, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		b.book.breaks("add", errDisk)
		first := b.queue(of, time.Minute)
		b.queues(of, 5, time.Minute)
		b.pass(again)
		for range 60 {
			if room, _ := b.Room(1); room != 0 {
				t.Fatalf("there is room for %d jobs", room)
			}
			b.pass(time.Minute)
		}
		mended := time.Now()
		b.book.breaks("add", nil)
		b.pass(10 * time.Minute)
		const told = 200 * time.Millisecond // the messages that bring the jobs again
		if of.done != 6 || of.lost != 0 || first.began.Sub(mended) > again+boot+told {
			t.Errorf("%d jobs ran of 6, GitHub ended %d, and the first is %s", of.done, of.lost, first)
		}
	})
}

// TestASetThatIsRefusedAloneHoldsNobody: its place goes to another set at once, also when the book
// took nobody before. It is tried again as after a start that failed, so its jobs stay at GitHub, and
// they run once the book takes it.
func TestASetThatIsRefusedAloneHoldsNobody(t *testing.T) {
	for name, before := range map[string]error{"from the first": ErrOver, "after a book that took nobody": errDisk} {
		t.Run(name, func(t *testing.T) {
			play(t, 1, func(b *bench) {
				alone, other := b.set(1, 1), b.set(2, 1)
				b.book.breaks("add 1", before)
				b.run()
				waits := b.queue(alone, time.Minute)
				b.pass(20 * time.Second)
				b.book.breaks("add 1", ErrOver)
				first := b.queues(other, 20, time.Minute)[0]
				b.pass(time.Hour)
				if other.done != 20 || first.began.Sub(first.queued) > again+boot+time.Second {
					t.Errorf("of the other set %d jobs ran of 20, and the first is %s", other.done, first)
				}
				room, _ := b.Room(1)
				if n := strings.Count(b.logged(), "a runner of the profile runpool: "+ErrOver.Error()); n < 5 || n > 10 || room != 0 || alone.lost != 0 {
					t.Errorf("it has room for %d jobs, GitHub ended %d, and it was refused %d times: %s", room, alone.lost, n, b.logged())
				}
				b.book.breaks("add 1", nil)
				b.pass(Wait(5) + 5*time.Minute)
				if waits.over.IsZero() {
					t.Errorf("once the book takes it its job is %s", waits)
				}
			})
		})
	}
}

// TestNoRoomIsKeptForAProfileWithNoImage, though its runners take the whole machine: the other sets have
// all of it, and its job runs once there is an image.
func TestNoRoomIsKeptForAProfileWithNoImage(t *testing.T) {
	play(t, 3, func(b *bench) {
		b.book.bare = "large"
		large, other := b.hub.make(1, 3), b.set(2, 1)
		s := b.served(large)
		s.Profile = "large"
		if err := b.Serve(s); err != nil {
			t.Fatal(err)
		}
		b.run()
		waits := b.queue(large, time.Minute)
		for i := range 60 {
			b.queue(other, time.Duration(20+i%7)*time.Minute)
		}
		b.pass(7 * time.Hour)
		if other.done < 50 || strings.Count(b.logged(), "level=") != 1 || !strings.Contains(b.logged(), "no image") {
			t.Errorf("of the other set %d jobs ran, and the log has %s", other.done, b.logged())
		}
		b.book.mu.Lock()
		b.book.bare = ""
		b.book.mu.Unlock()
		b.pass(3 * time.Hour)
		if waits.over.IsZero() || other.done != 60 {
			t.Errorf("once there is an image its job is %s, and %d of the others ran", waits, other.done)
		}
	})
}

// TestAJobThatWentStartsNobody, though the row of its runner was refused before, and the set has
// room again.
func TestAJobThatWentStartsNobody(t *testing.T) {
	play(t, 1, func(b *bench) {
		b.run()
		b.set(1, 1) // Nobody listens to it, but for what comes next.
		b.book.breaks("add", errDisk)
		b.Heard(1, 1, false)
		b.pass(time.Minute)
		b.Heard(1, 0, false)
		b.pass(again)
		b.book.breaks("add", nil)
		b.pass(again)
		if room, _ := b.Room(1); room != 1 || b.book.last != 0 {
			t.Errorf("there is room for %d jobs, and %d runners were started", room, b.book.last)
		}
	})
}

// TestASetHasRoomAgainWithItsFirstRow, and not once something else wakes the loop: the book took none
// until now, and GitHub may have more jobs for the set.
func TestASetHasRoomAgainWithItsFirstRow(t *testing.T) {
	play(t, 2, func(b *bench) {
		b.run()
		b.set(1, 1)
		b.book.breaks("add", errDisk)
		b.Heard(1, 1, false)
		b.pass(time.Minute)
		b.book.breaks("add", nil)
		b.pass(again)
		if room, _ := b.Room(1); room != 2 || b.book.last != 1 {
			t.Errorf("there is room for %d jobs, and %d runners were started", room, b.book.last)
		}
	})
}

// TestAProbeThatCannotBeRemovedIsNotTheLast: it finished, so it showed what it had to, and the set
// is tried again beside it.
func TestAProbeThatCannotBeRemovedIsNotTheLast(t *testing.T) {
	play(t, 2, func(b *bench) {
		of := b.set(1, 1)
		b.engine.broken = 1
		b.run()
		j := b.queue(of, time.Minute)
		for b.engine.stuck == "" {
			b.pass(time.Second)
			for _, r := range b.open() {
				if r.Purpose == Probe {
					b.hub.is(func() { b.engine.stuck = r.Name })
				}
			}
		}
		b.pass(2 * boot)
		b.hub.is(func() { b.engine.broken = 0 })
		b.pass(20 * time.Minute)
		if j.over.IsZero() || b.book.stands(1).Failures != 0 {
			t.Errorf("the job is %s, and the last starts of its set %+v", j, b.book.stands(1))
		}
	})
}

// TestARunnerThatCannotBeRemovedStopsNobody: it has its place without end, so after a while no
// room is kept for a set that needs the whole machine. That one is served once the place is free.
func TestARunnerThatCannotBeRemovedStopsNobody(t *testing.T) {
	play(t, 2, func(b *bench) {
		large, small := b.set(1, 2), b.set(2, 1)
		b.run()
		b.queue(small, time.Minute)
		b.pass(30 * time.Second)
		b.hub.is(func() { b.engine.stuck = b.open()[0].Name })
		b.pass(90 * time.Second)
		whole := b.queue(large, time.Minute)
		b.pass(time.Minute)
		b.queues(small, 20, 5*time.Minute)
		b.pass(2 * time.Hour)
		if small.done != 21 {
			t.Errorf("%d jobs that fit ran, of 21", small.done)
		}
		if room, _ := b.Room(1); room != 0 {
			t.Errorf("the set that does not fit has room for %d jobs", room)
		}
		if kept := b.open()[0]; kept.State != Finished || kept.AbsentAtGitHubSince.IsZero() { // It is let go there all the same.
			t.Errorf("the one that stays is %+v", kept)
		}
		b.hub.is(func() { b.engine.stuck = "" })
		b.pass(2 * time.Hour)
		if whole.over.IsZero() || large.lost > 0 {
			t.Errorf("the job of the whole machine is %s", whole)
		}
	})
}

// TestARunnerThatGitHubDoesNotLetGo is asked for again each minute, and not each time that the
// loop looks.
func TestARunnerThatGitHubDoesNotLetGo(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		j := b.queue(of, time.Hour)
		b.pass(2 * time.Second)
		of.cancel(j)
		b.hub.is(func() { of.refuses = true })
		b.pass(2*time.Minute + boot)
		before := of.asked
		for range 600 {
			b.Session(1, true)
			b.pass(time.Second)
		}
		if n := of.asked - before; n < 9 || n > 11 {
			t.Errorf("GitHub was asked %d times in ten minutes", n)
		}
		b.hub.is(func() { of.refuses = false })
		b.pass(2 * time.Minute)
		if len(b.open()) != 0 || b.book.last != 1 {
			t.Errorf("%d runners were started, and the book has %+v", b.book.last, b.open())
		}
	})
}

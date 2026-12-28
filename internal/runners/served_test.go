// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"strings"
	"testing"
	"time"
)

// TestTheSizeThatIsToldLastCounts for the next runner, and not for the one that runs. One that never
// fits is told, and stops no set for longer than it is so.
func TestTheSizeThatIsToldLastCounts(t *testing.T) {
	play(t, 2, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		first := b.queue(of, time.Hour)
		b.pass(time.Minute)
		becomes := func(size int64) error {
			b.hub.is(func() { of.size = cores(size) })
			return b.again(of)
		}
		if err := becomes(2); err != nil {
			t.Error(err)
		}
		second := b.queue(of, time.Hour)
		b.pass(2 * time.Minute)
		if all := b.open(); len(all) != 1 || all[0].Size != cores(1) {
			t.Errorf("beside the first the book has %+v", all)
		}
		b.pass(time.Hour)
		if all := b.open(); len(all) != 1 || all[0].Size != cores(2) || second.began.Before(first.over) {
			t.Errorf("after the first, which is %s, the book has %+v", first, all)
		}
		if err := becomes(3); err == nil || !strings.Contains(err.Error(), "the profile runpool can never run") {
			t.Errorf("its error is %v", err)
		}
		third := b.queue(of, time.Minute)
		b.pass(2 * time.Hour)
		if room, _ := b.Room(1); room != 0 || second.over.IsZero() || !third.began.IsZero() {
			t.Errorf("there is room for %d jobs, and the jobs are %s and %s", room, second, third)
		}
		if err := becomes(1); err != nil {
			t.Error(err)
		}
		b.pass(10 * time.Minute)
		if third.over.IsZero() {
			t.Errorf("the last job is %s", third)
		}
	})
}

// TestAPassStartsByTheSetThatItCounted, or a runner would have more than the room that was given.
func TestAPassStartsByTheSetThatItCounted(t *testing.T) {
	play(t, 2, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		s, added := b.served(of), b.book.added
		s.Size, s.Lasts = cores(2), time.Hour
		b.book.added = func(set int64) {
			added(set)
			if err := b.Serve(s); err != nil {
				t.Error(err)
			}
		}
		b.queue(of, time.Hour)
		b.queue(of, time.Hour)
		b.pass(time.Minute)
		if all := b.open(); len(all) != 2 || all[1].Size != cores(1) || all[1].StopDueAt.Sub(all[1].RegisteredAt) != 8*time.Hour || b.logged() != "" {
			t.Errorf("the book has %+v, and the log %q", all, b.logged())
		}
	})
}

// TestTheProfileAndTheTimeThatAreToldLastCount for the runner that starts after it, and not for the
// one that runs.
func TestTheProfileAndTheTimeThatAreToldLastCount(t *testing.T) {
	play(t, 2, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		first := b.queue(of, 2*time.Hour)
		b.pass(time.Minute)
		s := b.served(of)
		if s.Profile, s.Lasts = "another", time.Hour; b.Serve(s) != nil {
			t.Error("its profile does not fit")
		}
		second := b.queue(of, 2*time.Hour)
		b.pass(time.Minute)
		if all := b.open(); len(all) != 2 || all[0].Profile != "runpool" || all[1].Profile != "another" {
			t.Errorf("the book has %+v", all)
		}
		b.pass(3 * time.Hour)
		if first.over.IsZero() || !second.over.IsZero() || b.book.ends[JobTimeout] != 1 {
			t.Errorf("the jobs are %s and %s, and the runners finished as %v", first, second, b.book.ends)
		}
	})
}

// TestARowThatIsToldAgainCountsNoMore: the pool knows the number and the failures of its set better.
func TestARowThatIsToldAgainCountsNoMore(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		s := b.served(of)
		s.Said, s.Last = Number{AssignedJobs: 1, CountedAt: time.Now()}, Standing{Failures: 5, StartRetryAt: time.Now().Add(time.Hour)}
		if err := b.Serve(s); err != nil {
			t.Fatal(err)
		}
		b.pass(time.Minute)
		if n := b.book.started(); n != 0 {
			t.Errorf("%d runners were started for a number of the row", n)
		}
		j := b.queue(of, time.Minute)
		b.pass(2 * time.Minute)
		if j.over.IsZero() {
			t.Errorf("the set never failed, and its job is %s", j)
		}
	})
}

// TestServingAgainMakesNoNumberYoung: a job is over, GitHub does not say it, and a number that seems
// to be of after its end would start one more runner.
func TestServingAgainMakesNoNumberYoung(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		of.silent = true
		b.run()
		b.queue(of, time.Minute)
		b.pass(boot + time.Minute + time.Second)
		for range 10 {
			b.Close(1)
			if err := b.again(of); err != nil {
				t.Fatal(err)
			}
			b.pass(30 * time.Second)
		}
		if n := b.book.started(); n != 1 || of.done != 1 {
			t.Errorf("%d runners were started for one job, and %d ran", n, of.done)
		}
	})
}

// TestServingAgainForgetsNoJob: GitHub gave it to the set, its runner did not start, and no message
// says it again. It has the next one, and does not go back.
func TestServingAgainForgetsNoJob(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.engine.broken = 1
		b.run()
		j := b.queue(of, time.Minute)
		b.pass(boot + time.Second)
		b.hub.is(func() { b.engine.broken = 0 })
		b.Close(1)
		b.pass(time.Second)
		if err := b.again(of); err != nil {
			t.Error(err)
		}
		b.pass(10 * time.Minute)
		if j.strikes != 0 || j.began.Sub(j.queued) != boot+Wait(1)+boot {
			t.Errorf("the job is %s, and went back %d times", j, j.strikes)
		}
	})
}

// TestServingAgainForgetsNoFailure: no start comes before the pause of the last one is over, however
// often its set closes and serves again, and each pause is longer than the one before it.
func TestServingAgainForgetsNoFailure(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.engine.broken = 1
		var began []time.Time
		b.book.added = func(int64) { began = append(began, time.Now()) }
		b.run()
		b.queue(of, time.Minute)
		for range 15 * 60 {
			b.Close(1)
			if err := b.again(of); err != nil {
				t.Fatal(err)
			}
			b.pass(time.Second)
		}
		b.stop()
		for i := 1; i < len(began); i++ {
			if paused := began[i].Sub(began[i-1]) - boot; paused < Wait(i) {
				t.Errorf("start %d came %s after the one before it had failed; want %s", i+1, paused, Wait(i))
			}
		}
		if last := b.book.stands(1); len(began) < 4 || last.Failures != len(began) {
			t.Errorf("%d runners were started, and the last starts of the set are %+v", len(began), last)
		}
	})
}

// TestAProfileThatLeftTheConfiguration has no size. The job of before goes on to its end in the place
// that its row says, and nobody else starts. That is no trouble.
func TestAProfileThatLeftTheConfiguration(t *testing.T) {
	play(t, 2, func(b *bench) {
		of, other := b.set(1, 1), b.set(2, 2)
		b.run()
		j := b.queue(of, 2*time.Hour)
		b.pass(time.Minute)
		b.stop()
		size := of.size
		of.size = Resources{}
		b.start(2)
		next, waits := b.queue(of, time.Minute), b.queue(other, time.Minute)
		b.pass(4 * time.Hour)
		if room, _ := b.Room(1); room != 0 || j.over.Sub(j.began) != 2*time.Hour || !next.began.IsZero() || b.logged() != "" {
			t.Errorf("there is room for %d jobs, the jobs are %s and %s, and the log has %q", room, j, next, b.logged())
		}
		if waits.over.IsZero() || waits.began.Before(j.over) {
			t.Errorf("the job of the whole machine is %s", waits)
		}
		if b.hub.is(func() { of.size = size }); b.again(of) != nil {
			t.Error("the profile that came back does not fit")
		}
		b.pass(10 * time.Minute)
		if next.over.IsZero() {
			t.Errorf("once it is back its job is %s", next)
		}
	})
}

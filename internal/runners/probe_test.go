// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// tried is a trial of a test, which leaves a container on the machine.
type tried struct {
	runner      Runner
	began, over time.Time // of its Run
	answered    time.Time
	err         error
}

// tries asks the pool for a probe that takes a time, of a size in cores.
func (b *bench) tries(ctx context.Context, size int64, takes time.Duration) *tried {
	return b.triesFor(ctx, size, takes, 24*time.Hour, nil)
}

// triesFor has it last for a time at the most, and says how it went.
func (b *bench) triesFor(ctx context.Context, size int64, takes, lasts time.Duration, says error) *tried {
	one, pool := new(tried), b.Pool
	b.many.Go(func() {
		err := pool.Probe(ctx, Trial{Profile: "java", Size: cores(size), Image: Image{"java", "sha256:1", "2.339.1"}, Lasts: lasts,
			Run: func(ctx context.Context, r Runner) error {
				b.hub.is(func() {
					one.runner, one.began = r, time.Now()
					b.engine.there[r.Name] = &container{busy: newEvent(), over: newEvent(), stop: newEvent()}
				})
				err := rest(ctx, takes)
				b.hub.is(func() { one.over = time.Now() })
				return errors.Join(err, says)
			}})
		b.hub.is(func() { one.answered, one.err = time.Now(), err })
	})
	b.pass(0)
	return one
}

// gone judges that nothing is left of any probe.
func (b *bench) gone() {
	b.Helper()
	for _, r := range b.open() {
		if r.Purpose == Probe {
			b.Errorf("the book has %+v", r)
		}
	}
	for name := range b.engine.there {
		if strings.HasPrefix(name, "java-") {
			b.Errorf("the machine has something of %s", name)
		}
	}
}

// TestATrialTakesTheRoomOfAJob: it runs beside one, and the next one waits until it is gone. Its row
// says what it is, and GitHub never hears of it.
func TestATrialTakesTheRoomOfAJob(t *testing.T) {
	play(t, 2, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		first := b.queue(of, time.Hour)
		b.pass(time.Minute)
		probe := b.tries(b.Context(), 1, 10*time.Minute)
		b.pass(time.Second)
		next := b.queue(of, time.Minute)
		b.pass(9 * time.Minute)
		if first.began.IsZero() || !next.began.IsZero() || probe.began.IsZero() || !probe.over.IsZero() {
			t.Errorf("the job is %s, the next %s, and the probe began at %s", first, next, probe.began)
		}
		want := Runner{ID: 2, Name: probe.runner.Name, Profile: "java", Size: cores(1), Image: Image{"java", "sha256:1", "2.339.1"}, Purpose: Probe, State: Creating}
		if all := b.open(); len(all) != 2 || all[1] != want || probe.runner != want {
			t.Errorf("the book has %+v, and it was told to be %+v", all, probe.runner)
		}
		b.pass(5 * time.Minute)
		if probe.err != nil || next.over.IsZero() || next.began.Sub(probe.over) > boot+turn {
			t.Errorf("the probe ended at %s with %v, and the next job is %s", probe.over, probe.err, next)
		}
		b.gone()
		if b.hub.last != 2 || b.logged() != "" {
			t.Errorf("GitHub made %d runners for two jobs, and the log has %s", b.hub.last, b.logged())
		}
	})
}

// TestATrialHasItsTurn on a machine that is always full, whatever its size: each scale set goes
// before it once at the most.
func TestATrialHasItsTurn(t *testing.T) {
	const lasts = 5 * time.Minute
	for name, size := range map[string]int64{"of one place": 1, "of all of them": 3} {
		t.Run(name, func(t *testing.T) {
			play(t, 3, func(b *bench) {
				for id := range int64(4) {
					of := b.set(id+1, 1)
					for range 200 {
						b.queue(of, lasts)
					}
				}
				b.run()
				b.pass(time.Hour)
				asked, probe := time.Now(), b.tries(b.Context(), size, time.Minute)
				b.pass(30 * time.Minute)
				if waited := probe.began.Sub(asked); probe.over.IsZero() || waited > 3*(boot+lasts) {
					t.Errorf("it waited for %s", waited)
				}
				b.pass(3 * time.Hour)
				for _, of := range b.hub.sets {
					if of.done < 30 || of.lost > 0 {
						t.Errorf("the set %d had %d jobs done and %d lost", of.set, of.done, of.lost)
					}
				}
			})
		})
	}
}

// TestATrialKeepsItsPlace before a job that came later.
func TestATrialKeepsItsPlace(t *testing.T) {
	play(t, 1, func(b *bench) {
		first := b.queue(b.set(1, 1), 2*time.Minute)
		b.set(2, 1)
		b.run()
		b.pass(time.Minute)
		probe := b.tries(b.Context(), 1, time.Minute)
		b.pass(time.Second)
		var later time.Time
		b.book.added = func(int64) { later = time.Now() }
		b.Heard(2, 1, false)
		b.pass(3 * time.Minute)
		if probe.began.Before(first.over) || probe.began.Sub(first.over) > time.Second || later.Before(probe.over) {
			t.Errorf("the job is %s, the probe began at %s, and the job after it at %s", first, probe.began, later)
		}
	})
}

// TestATrialRunsWhileNoJobMay, since what lets jobs start may wait for it.
func TestATrialRunsWhileNoJobMay(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.Admit(false)
		b.run()
		job := b.queue(of, time.Minute)
		b.pass(time.Hour)
		asked, probe := time.Now(), b.tries(b.Context(), 1, time.Minute)
		b.pass(time.Hour)
		if !probe.began.Equal(asked) || probe.err != nil || !job.began.IsZero() {
			t.Errorf("the probe began %s after it was asked for and gave %v, and the job is %s", probe.began.Sub(asked), probe.err, job)
		}
		b.Admit(true)
		b.pass(5 * time.Minute)
		if job.over.IsZero() {
			t.Errorf("the job is %s", job)
		}
	})
}

// TestTrialsAtOnce run beside each other where they fit, and else in the order in which they came,
// also before the pool runs.
func TestTrialsAtOnce(t *testing.T) {
	const lasts = 10 * time.Minute
	for places, want := range map[int64][]time.Duration{1: {0, lasts, 2 * lasts}, 2: {0, 0, lasts}, 3: {0, 0, 0}} {
		play(t, places, func(b *bench) {
			all := []*tried{b.tries(b.Context(), 1, lasts), b.tries(b.Context(), 1, lasts), b.tries(b.Context(), 1, lasts)}
			b.run()
			b.pass(time.Hour)
			for i, one := range all {
				if waited := one.began.Sub(all[0].began); one.err != nil || waited != want[i] {
					t.Errorf("with %d places the one %d waited for %s and gave %v", places, i, waited, one.err)
				}
			}
			b.gone()
		})
	}
}

// TestATrialThatTheBookRefuses begins as soon as the book takes it, with no other runner meanwhile.
// It is given up when the book would refuse it each time, or at once when nobody wants it any more.
func TestATrialThatTheBookRefuses(t *testing.T) {
	play(t, 2, func(b *bench) {
		b.run()
		b.book.breaks("add", errDisk)
		asked := time.Now()
		ctx, leave := context.WithTimeout(b.Context(), 28*time.Second)
		defer leave()
		waits, leaves := b.tries(b.Context(), 1, time.Minute), b.tries(ctx, 1, time.Minute)
		b.pass(70 * time.Second) // Not a whole minute, when the loop is woken anyway.
		if !errors.Is(leaves.err, context.DeadlineExceeded) || leaves.answered.Sub(asked) != 28*time.Second || !waits.began.IsZero() || b.book.started() != 0 {
			t.Errorf("the one that was left gave %v after %s, and the other one began at %s", leaves.err, leaves.answered.Sub(asked), waits.began)
		}
		if n, asked := strings.Count(b.logged(), errDisk.Error()), b.book.changes(); n != 2 || asked > int((70+28)*time.Second/again)+2 {
			t.Errorf("the refusal of two is logged %d times, and the book was asked %d times: %s", n, asked, b.logged())
		}
		b.book.breaks("add", nil)
		b.pass(again)
		if waits.began.IsZero() || b.book.started() != 1 {
			t.Errorf("it began at %s, and %d runners have a row", waits.began, b.book.started())
		}
		b.book.breaks("add", ErrOver)
		if never := b.tries(b.Context(), 1, time.Minute); !errors.Is(never.err, ErrOver) {
			t.Errorf("one that the book has no use for gave %v", never.err)
		}
	})
}

// TestABookThatRefusesATrialIsLeftAlone for a while, however often the loop is woken.
func TestABookThatRefusesATrialIsLeftAlone(t *testing.T) {
	play(t, 1, func(b *bench) {
		b.run()
		b.book.breaks("add", errDisk)
		ctx, leave := context.WithTimeout(b.Context(), time.Minute)
		defer leave()
		b.tries(ctx, 1, time.Minute)
		for range 30 {
			b.Admit(true)
			b.pass(time.Second)
		}
		if n := b.book.changes(); n < 2 || n > int(30*time.Second/again)+1 {
			t.Errorf("it was asked %d times in 30s", n)
		}
	})
}

// TestATrialThatIsLeftAsItsRowIsWritten has the reason for which it was left, whatever the book does.
// One that has its turn after it in the same pass, and is left by then, never begins.
func TestATrialThatIsLeftAsItsRowIsWritten(t *testing.T) {
	for _, refuses := range []error{nil, errDisk} {
		play(t, 2, func(b *bench) {
			b.Book = unhurried{Ledger: b.book, adds: 10 * time.Second}
			b.book.breaks("add", refuses)
			ctx, leave := context.WithTimeout(b.Context(), 5*time.Second)
			defer leave()
			first, second := b.tries(ctx, 1, time.Hour), b.tries(ctx, 1, time.Hour)
			b.run()
			b.pass(30 * time.Second)
			for _, one := range []*tried{first, second} {
				if !errors.Is(one.err, context.DeadlineExceeded) || errors.Is(one.err, errDisk) {
					t.Errorf("of a book that gives %v the answer is %v", refuses, one.err)
				}
			}
			if first.answered.Before(first.over) {
				t.Errorf("it was answered %s before it was over", first.over.Sub(first.answered))
			}
			if n := b.book.changes(); !second.began.IsZero() || refuses != nil && n != 1 {
				t.Errorf("the second began at %s, and the book was asked %d times", second.began, n)
			}
			b.gone()
		})
	}
}

// TestATrialTakesTheTurnOfNoSet, whichever row that one has: a job runs beside it where both fit, also
// while the book takes no trial.
func TestATrialTakesTheTurnOfNoSet(t *testing.T) {
	play(t, 2, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		b.book.breaks("add 0", errDisk)
		waits := b.tries(b.Context(), 1, time.Minute)
		job := b.queue(of, time.Minute)
		b.pass(2 * time.Minute)
		if job.over.IsZero() || !waits.began.IsZero() {
			t.Errorf("the job is %s, and the probe began at %s", job, waits.began)
		}
	})
}

// TestATrialThatHasNoRoomHoldsNobody: none is kept for one that waits for a runner that the machine
// does not let go.
func TestATrialThatHasNoRoomHoldsNobody(t *testing.T) {
	play(t, 2, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		b.queue(of, time.Minute)
		b.pass(time.Minute)
		b.hub.is(func() { b.engine.stuck = b.open()[0].Name })
		b.pass(clears + 2*time.Minute)
		waits := b.tries(b.Context(), 2, time.Minute)
		job := b.queue(of, time.Minute)
		b.pass(5 * time.Minute)
		if job.over.IsZero() || !waits.began.IsZero() {
			t.Errorf("the job is %s, and the probe began at %s", job, waits.began)
		}
		b.hub.is(func() { b.engine.stuck = "" })
		b.pass(time.Minute)
		if waits.began.IsZero() {
			t.Error("once the machine is free the probe does not begin")
		}
	})
}

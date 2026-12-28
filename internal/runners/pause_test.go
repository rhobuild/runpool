// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// nobody is asked for anything, and holds nobody.
func nobody() (GitHub, *Hold) { return new(remote), new(Hold) }

// TestARowHoldsASetNoLongerThanItsFailures: the clock of the machine may be put back while
// no controller runs, and the row has a moment of the clock before.
func TestARowHoldsASetNoLongerThanItsFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		failures    int
		left, waits time.Duration
	}{
		"a clock that was a day ahead":  {1, 24*time.Hour + 30*time.Second, 30 * time.Second},
		"the same, after many failures": {7, 24*time.Hour + 10*time.Minute, 10 * time.Minute},
		"the rest of a wait":            {2, 20 * time.Second, 20 * time.Second},
		"a wait that is over":           {2, -time.Hour, -time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, at := New(Parts{GitHub: nobody}, Standing{tc.failures, time.Now().Add(tc.left)}).Next()
				if waits := time.Until(at); waits != tc.waits {
					t.Errorf("the next start waits %s; want %s", waits, tc.waits)
				}
			})
		})
	}
}

// TestAWaitThatARowGaveIsOfTheProgram: with the moment of the row a clock that is put
// back while the program runs would make the set wait for the difference. A time of Go
// has its part of the program's own clock until Round takes it away.
func TestAWaitThatARowGaveIsOfTheProgram(t *testing.T) {
	row := Standing{Failures: 1, StartRetryAt: time.Now().Round(0).Add(20 * time.Second)}
	if _, at := New(Parts{GitHub: nobody}, row).Next(); at == at.Round(0) {
		t.Error("the next start goes by the clock of the machine")
	}
}

// unhurried is a book that takes a while for some steps.
type unhurried struct {
	Ledger
	adds, provisions time.Duration
}

func (u unhurried) AddRunner(ctx context.Context, r Runner, room Resources) (Runner, error) {
	if err := rest(ctx, u.adds); err != nil {
		return Runner{}, err
	}
	return u.Ledger.AddRunner(ctx, r, room)
}

func (u unhurried) MarkRunnerProvisioned(ctx context.Context, id int64) error {
	if err := rest(ctx, u.provisions); err != nil {
		return err
	}
	return u.Ledger.MarkRunnerProvisioned(ctx, id)
}

// TestNobodyStartsInAPauseThatBeganInThePass: the first of a set gets nowhere while those after it are
// still written down. The next one starts as the pause ends.
func TestNobodyStartsInAPauseThatBeganInThePass(t *testing.T) {
	const adds = 2 * boot
	for name, tc := range map[string]struct {
		begins func(b *bench, of *remote)
		lasts  time.Duration
	}{
		"its start failed":        {func(b *bench, _ *remote) { b.engine.broken = 1 }, Wait(1)},
		"GitHub asked it to wait": {func(_ *bench, of *remote) { of.limit = 2 * time.Minute }, 2 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, 3, func(b *bench) {
				b.Book = unhurried{Ledger: b.book, adds: adds}
				b.Admit(false)
				b.run()
				tc.begins(b, b.set(1, 1))
				b.set(2, 1)
				b.Heard(1, 2, false)
				b.Heard(2, 1, false)
				b.pass(time.Second)
				var began []time.Duration
				at := time.Now()
				b.book.added = func(set int64) {
					if set == 1 {
						began = append(began, time.Since(at)-adds)
					}
				}
				b.Admit(true) // One pass finds all three jobs. That of the other set is the second.
				b.pass(adds + boot + tick)
				b.hub.is(func() { b.engine.broken = 0 })
				b.pass(tc.lasts + adds)
				if want := []time.Duration{0, adds + boot + tc.lasts}; !slices.Equal(began, want) {
					t.Errorf("its runners are asked for after %s; want %s", began, want)
				}
			})
		})
	}
}

// TestAGoodStartEndsTheWaitOfItsSet at once: it began before the others failed, and shows that the
// machine starts runners again.
func TestAGoodStartEndsTheWaitOfItsSet(t *testing.T) {
	const boots = 30 * time.Second
	play(t, 2, func(b *bench) {
		b.set(1, 1)
		b.engine.boots = boots
		b.run()
		b.Heard(1, 1, false)
		b.pass(time.Second)
		b.hub.is(func() { b.engine.broken, b.engine.boots = 1, 0 })
		b.Heard(1, 2, false)
		b.pass(boots - 2*time.Second)
		b.hub.is(func() { b.engine.broken = 0 })
		failed := b.book.started()
		b.pass(time.Second)
		if n := b.book.started(); failed < 2 || n != failed+1 {
			t.Errorf("%d runners began before it was ready, and %d after it", failed, n-failed)
		}
	})
}

// TestAPlaceThatIsNotTakenIsForTheNext at once: before the turn of its set came in the pass, GitHub
// asked somebody else who has the same credential to wait.
func TestAPlaceThatIsNotTakenIsForTheNext(t *testing.T) {
	const adds = 2 * boot
	play(t, 2, func(b *bench) {
		b.Book = unhurried{Ledger: b.book, adds: adds}
		b.Admit(false)
		b.run()
		for id := range int64(3) {
			b.set(id+1, 1)
			b.Heard(id+1, 1, false)
		}
		b.pass(time.Second)
		b.Admit(true)
		b.pass(boot)
		b.hub.sets[2].hold.Heard(&Limited{For: time.Hour, Err: errWorks})
		b.pass(2*adds - boot)
		if all := b.open(); len(all) != 2 || all[0].ScaleSetID != 1 || all[1].ScaleSetID != 3 {
			t.Errorf("the book has %+v", all)
		}
	})
}

// TestWhoIsTooManyGoesBeforeAnotherIsWrittenDown, which may take long: this one is still to get its
// credential, and gets none.
func TestWhoIsTooManyGoesBeforeAnotherIsWrittenDown(t *testing.T) {
	const adds = 2 * boot
	play(t, 2, func(b *bench) {
		b.Book = unhurried{Ledger: b.book, adds: adds}
		of := b.set(1, 1)
		b.set(2, 1)
		b.run()
		j := b.queue(of, time.Minute)
		b.pass(adds + time.Second)
		var once sync.Once
		b.book.mu.Lock()
		b.book.after["runners"] = func() { once.Do(func() { <-time.After(time.Second) }) }
		b.book.mu.Unlock()
		b.wake()
		b.pass(time.Second / 2)
		of.cancel(j) // One pass finds this and the job of the other set.
		b.Heard(2, 1, false)
		b.pass(boot)
		b.hub.is(func() {
			if of.last != 0 || b.book.started() != 1 {
				t.Errorf("GitHub was asked for %d runners, and %d were written down before that", of.last, b.book.started())
			}
		})
		b.pass(adds)
		if n := b.book.started(); n != 2 {
			t.Errorf("%d runners were started", n)
		}
	})
}

// TestABookThatRefusesAStepIsAFailure of the set, which waits as after any other.
func TestABookThatRefusesAStepIsAFailure(t *testing.T) {
	for _, step := range []string{"provisioned", "registered"} {
		t.Run(step, func(t *testing.T) {
			play(t, 1, func(b *bench) {
				of := b.set(1, 1)
				b.book.breaks(step, errDisk)
				b.run()
				b.queue(of, time.Minute)
				b.pass(4*boot + Wait(1) + Wait(2) + Wait(3))
				if n := b.book.started(); n != 4 {
					t.Errorf("%d runners were started in the time of 4", n)
				}
			})
		})
	}
}

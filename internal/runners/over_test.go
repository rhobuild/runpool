// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"fmt"
	"testing"
	"time"
)

// TestASetIsOverOnceNobodyHasARunnerOfIt, and the book says so.
func TestASetIsOverOnceNobodyHasARunnerOfIt(t *testing.T) {
	for name, keeps := range map[string]func(b *bench, of *remote) (mend func()){
		"the machine": func(b *bench, _ *remote) func() {
			b.engine.stuck = b.open()[0].Name
			return func() { b.engine.stuck = "" }
		},
		"GitHub": func(_ *bench, of *remote) func() {
			of.away = true
			return func() { of.away = false }
		},
		"the book": func(b *bench, _ *remote) func() {
			b.refuses(errDisk)
			return func() { b.refuses(nil) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, 1, func(b *bench) {
				of := b.set(1, 1)
				b.run()
				b.queue(of, 5*time.Minute)
				b.pass(time.Minute)
				var mend func()
				b.hub.is(func() { mend = keeps(b, of) })
				b.Close(1)
				b.pass(time.Hour)
				if b.Close(1) || of.done != 1 {
					t.Errorf("%d jobs ran, and the book has %+v", of.done, b.open())
				}
				b.hub.is(mend)
				b.pass(Wait(5))
				if !b.Close(1) {
					t.Errorf("it is not over, and the book has %+v", b.open())
				}
			})
		})
	}
}

// TestAJobThatGitHubStillCountsHoldsNoSet, since nobody has a runner for it. What is found of the
// count is written down all the same.
func TestAJobThatGitHubStillCountsHoldsNoSet(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		of.silent = true
		b.run()
		b.queue(of, time.Minute)
		b.pass(30 * time.Second)
		b.Close(1)
		b.pass(time.Hour)
		if !b.Close(1) || len(b.open()) != 1 {
			t.Errorf("it is over: %t. The book has %+v", b.Close(1), b.open())
		}
		b.Heard(1, 0, false)
		b.pass(2 * lags)
		if len(b.open()) != 0 {
			t.Errorf("GitHub counts none, and the book has %+v", b.open())
		}
	})
}

// TestAJobWithNoRunnerGoesBackAsItsSetCloses, and it does not hold the set: its runner had just failed
// to start, and the next one had to wait. It runs once the set serves again.
func TestAJobWithNoRunnerGoesBackAsItsSetCloses(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.engine.broken = 1
		b.run()
		j := b.queue(of, time.Minute)
		b.pass(boot + time.Second)
		b.hub.is(func() { b.engine.broken = 0 })
		b.Close(1)
		b.pass(time.Second)
		b.hub.is(func() {
			if !b.Close(1) || len(of.here) != 1 {
				t.Errorf("GitHub has given it %d jobs, and it is over: %t", len(of.here), b.Close(1))
			}
		})
		b.pass(lapse)
		b.hub.is(func() {
			if j.strikes != 1 || len(of.queue) != 1 || b.book.started() != 1 {
				t.Errorf("the job is %s and went back %d times, and %d runners were started", j, j.strikes, b.book.started())
			}
		})
		if err := b.again(of); err != nil {
			t.Error(err)
		}
		b.pass(5 * time.Minute)
		if j.over.IsZero() || j.strikes != 1 {
			t.Errorf("once it serves again the job is %s, and went back %d times", j, j.strikes)
		}
	})
}

// TestASetIsOverThoughTheMachineAdmitsNobody, since its runners go on to their end all the same.
func TestASetIsOverThoughTheMachineAdmitsNobody(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		b.queue(of, time.Minute)
		b.pass(30 * time.Second)
		b.Admit(false)
		b.Close(1)
		b.pass(10 * time.Minute)
		if !b.Close(1) || of.done != 1 {
			t.Errorf("%d jobs ran, and the book has %+v", of.done, b.open())
		}
	})
}

// TestNobodyLeadsARunnerThatGitHubHasNoMore: it could not be asked, and once it has taken the runner
// away by itself somebody else writes that down.
func TestNobodyLeadsARunnerThatGitHubHasNoMore(t *testing.T) {
	for name, ends := range map[string]func(of *remote){
		"its credential is no more": func(of *remote) { of.hold = nil },
		"GitHub does not answer":    func(of *remote) { of.away = true },
	} {
		for _, restarts := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", name, restarts), func(t *testing.T) {
				play(t, 1, func(b *bench) {
					of := b.set(1, 1)
					b.run()
					b.queue(of, time.Minute)
					b.pass(30 * time.Second)
					b.hub.is(func() { ends(of) })
					b.Close(1)
					b.pass(time.Hour)
					if restarts {
						b.restart(1, time.Second)
						b.Close(1)
						b.pass(time.Hour)
					}
					if all := b.open(); len(all) != 1 || all[0].State != Removed || len(b.crew.names()) != 1 || b.Close(1) {
						t.Fatalf("somebody leads %v, and the book has %+v", b.crew.names(), all)
					}
					if err := b.book.RecordRunnerAbsent(b.Context(), b.open()[0].ID); err != nil {
						t.Fatal(err)
					}
					b.pass(each)
					if led := b.crew.names(); len(led) != 0 || !b.Close(1) {
						t.Errorf("somebody leads %v, and the book has %+v", led, b.open())
					}
				})
			})
		}
	}
}

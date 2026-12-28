// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestNoStepIsWrittenBeforeTheOneBeforeIt: the book refuses one step alone. It has it as soon as it
// takes it, with those that came after it, and each says when it came about.
func TestNoStepIsWrittenBeforeTheOneBeforeIt(t *testing.T) {
	for _, tc := range []struct{ refused, first string }{
		{"started", "busy"}, {"busy", "busy"}, {"finished", "busy"}, {"removed", "busy"},
		{"failed", "failed"}, {"finished", "failed"}, {"removed", "failed"},
	} {
		t.Run(tc.refused+" after "+tc.first, func(t *testing.T) {
			play(t, 1, func(b *bench) {
				of := b.set(1, 1)
				of.silent, b.engine.broken = true, 1
				b.run()
				j := b.queue(of, time.Minute)
				if tc.first == "busy" { // A start that fails comes before it, or a good one is no news.
					b.pass(boot + time.Second)
					b.hub.is(func() { b.engine.broken = 0 })
				}
				var written []string
				b.book.keepsIn(&written, "started", "failed", "busy", "finished", "absent", "removed")
				b.book.breaks(tc.refused, errDisk)
				b.pass(Wait(1) + boot + time.Minute + tells + again)
				if n := len(b.engine.there); n != 0 {
					t.Errorf("the machine has %d runners", n)
				}
				at := func(step string) int { return slices.Index(written, step) }
				if ended := tc.refused == "removed"; at("finished") >= 0 != ended || at("absent") >= 0 && !ended || at("removed") >= 0 {
					t.Errorf("without %s the book has %v", tc.refused, written)
				}
				b.book.breaks(tc.refused, nil)
				b.pass(again)
				if at(tc.refused) < 0 || at(tc.first) < 0 || at(tc.first) > at("finished") || at("finished") > min(at("absent"), at("removed")) {
					t.Errorf("then it has %v", written)
				}
				if r := b.open()[0]; tc.first == "busy" && (!r.FirstBusyAt.Equal(j.began.Truncate(tick)) || !r.FinishedAt.Equal(j.over.Truncate(tick))) {
					t.Errorf("the job is %s, and its row has %+v", j, r)
				}
			})
		})
	}
}

// TestTheContainersStayForTheBook to have how their runner finished, and not for longer: they may be
// what fills its disk.
func TestTheContainersStayForTheBook(t *testing.T) {
	const refused, slow = 15 * time.Second, 5*time.Minute + 15*time.Second // three tries, and a turn for each runner
	for name, tc := range map[string]struct {
		book        func(m *memory)
		least, most time.Duration
	}{
		"it takes the end":             {func(*memory) {}, 0, 0},
		"it refuses the end":           {func(m *memory) { m.breaks("finished", errDisk) }, refused, refused},
		"it refused the job before it": {func(m *memory) { m.breaks("busy", errDisk) }, refused, refused + again},
		"it gives no answer":           {func(m *memory) { m.breaks("finished", context.DeadlineExceeded) }, slow, slow},
		"it hangs":                     {func(m *memory) { m.after["finished"] = func() { <-time.After(time.Hour) } }, slow, slow},
		"it took the job late, and gives no answer to the end": {func(m *memory) {
			m.breaks("busy", errDisk)
			time.AfterFunc(boot+again/2, func() { m.breaks("busy", nil) })
			m.breaks("finished", context.DeadlineExceeded)
		}, slow, slow},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, 1, func(b *bench) {
				of := b.set(1, 1)
				of.silent = true
				tc.book(b.book)
				b.run()
				j := b.queue(of, time.Minute)
				b.pass(boot + 30*time.Second)
				runner := b.open()[0].Name
				for b.engine.container(runner) != nil && b.Context().Err() == nil {
					b.pass(time.Second)
				}
				if stayed := time.Since(j.over); stayed < tc.least || stayed > tc.most+time.Second {
					t.Errorf("they stayed for %s", stayed)
				}
			})
		})
	}
}

// TestAnEndThatTheBookHasKeepsNoContainers, nor is it told again: a controller stopped before it had
// removed them, and the next one finds a book that takes nothing.
func TestAnEndThatTheBookHasKeepsNoContainers(t *testing.T) {
	for _, why := range []error{errDisk, context.DeadlineExceeded} {
		t.Run(why.Error(), func(t *testing.T) {
			play(t, 1, func(b *bench) {
				of := b.set(1, 1)
				b.run()
				b.queue(of, time.Minute)
				b.pass(boot + time.Second)
				b.hub.is(func() { b.engine.stuck = b.open()[0].Name })
				b.pass(2 * time.Minute)
				b.refuses(why)
				b.stop()
				b.hub.is(func() { b.engine.stuck = "" })
				told, had := b.logged(), b.open()[0]
				b.start(1)
				b.pass(time.Second)
				if n := len(b.engine.there); n != 0 || had.State != Finished {
					t.Errorf("the machine has %d runners, and the book had %+v", n, had)
				}
				if more := strings.TrimPrefix(b.logged(), told); strings.Contains(more, "finished") {
					t.Errorf("the log has %s", more)
				}
			})
		})
	}
}

// halting is a book that takes a while for each step, one at a time, and gives no answer to whoever
// waits for longer than five seconds.
type halting struct {
	Ledger
	takes time.Duration
	one   chan struct{}
}

func (h halting) take(ctx context.Context, do func(context.Context, int64) error, id int64) error {
	ctx, enough := context.WithTimeout(ctx, 5*time.Second)
	defer enough()
	select {
	case h.one <- struct{}{}:
		defer func() { <-h.one }()
	case <-ctx.Done():
		return fmt.Errorf("another call has the book: %w", ctx.Err())
	}
	if err := rest(ctx, h.takes); err != nil {
		return err
	}
	return do(ctx, id)
}

func (h halting) MarkRunnerFinished(ctx context.Context, id int64, end End) error {
	return h.take(ctx, func(ctx context.Context, id int64) error { return h.Ledger.MarkRunnerFinished(ctx, id, end) }, id)
}

func (h halting) MarkRunnerRemoved(ctx context.Context, id int64) error {
	return h.take(ctx, h.Ledger.MarkRunnerRemoved, id)
}

func (h halting) RecordRunnerAbsent(ctx context.Context, id int64) error {
	return h.take(ctx, h.Ledger.RecordRunnerAbsent, id)
}

// TestASlowBookHasEachEndBeforeTheContainersGo, also when all the runners of a machine finish at
// once and most of them wait in vain for their turn: a kill in between would lose how one ended.
func TestASlowBookHasEachEndBeforeTheContainersGo(t *testing.T) {
	const all = 12
	play(t, all, func(b *bench) {
		b.Book = halting{b.book, 1500 * time.Millisecond, make(chan struct{}, 1)}
		of := b.set(1, 1)
		b.run()
		for range all {
			b.queue(of, 5*time.Minute)
		}
		b.pass(boot + 5*time.Minute - time.Second)
		for range 5 * 60 {
			b.pass(time.Second)
			for _, r := range b.open() {
				if r.State == Registered && b.engine.container(r.Name) == nil {
					t.Fatalf("the machine has nothing of %s, and the book does not say that it finished", r.Name)
				}
			}
		}
		if n := len(b.engine.there); n != 0 || of.done != all || strings.Contains(b.logged(), "leaves the machine") {
			t.Errorf("%d jobs ran, the machine has %d runners, and the log has %s", of.done, n, b.logged())
		}
	})
}

// TestAStepThatTheBookHasNoUseForHoldsNoOther, since it is behind the runner. Nor does it when that
// is learned as the controller stops.
func TestAStepThatTheBookHasNoUseForHoldsNoOther(t *testing.T) {
	for _, stops := range []bool{false, true} {
		t.Run(fmt.Sprintf("stops %t", stops), func(t *testing.T) {
			play(t, 1, func(b *bench) {
				of := b.set(1, 1)
				var written []string
				b.book.keepsIn(&written, "finished", "absent", "removed")
				b.book.breaks("busy", ErrOver)
				if stops {
					b.book.breaks("busy", errDisk)
				}
				b.run()
				b.queue(of, time.Minute)
				b.pass(5 * time.Minute)
				if stops {
					b.book.breaks("busy", ErrOver)
					b.stop()
				}
				b.book.mu.Lock()
				defer b.book.mu.Unlock()
				// The last two come at one moment, in any order.
				if len(written) != 3 || written[0] != "finished" || strings.Contains(b.logged(), "the controller ends") {
					t.Errorf("the book took %v, and the log has %s", written, b.logged())
				}
			})
		})
	}
}

// TestAStopWaitsForNoBook for longer than five seconds in all, and says what it leaves.
func TestAStopWaitsForNoBook(t *testing.T) {
	for name, tc := range map[string]struct {
		runners      int64
		takes, waits time.Duration
		leaves       bool
	}{
		"it is slow with one":   {1, time.Second, 3 * time.Second, false},
		"it is slow with eight": {8, 2 * time.Second, 5 * time.Second, true},
		"it never answers":      {1, time.Hour, 5 * time.Second, true},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, tc.runners, func(b *bench) {
				b.Book = halting{b.book, tc.takes, make(chan struct{}, 1)}
				of := b.set(1, 1)
				of.silent = true
				b.run()
				for range tc.runners {
					b.queue(of, time.Minute)
				}
				b.pass(boot + time.Minute) // They finished just now.
				began := time.Now()
				b.stop()
				if took := time.Since(began); took > tc.waits {
					t.Errorf("the stop took %s", took)
				}
				if left := strings.Contains(b.logged(), "that it is finished"); left != tc.leaves {
					t.Errorf("the log has %q", b.logged())
				}
			})
		})
	}
}

// TestAStopTakesNothingAway, nor says that it does, though the time that the containers stay for the
// book ends while it is asked for the last time.
func TestAStopTakesNothingAway(t *testing.T) {
	play(t, 1, func(b *bench) {
		b.Book = halting{b.book, time.Hour, make(chan struct{}, 1)}
		of := b.set(1, 1)
		of.silent = true
		b.run()
		b.queue(of, time.Minute)
		b.pass(boot + time.Minute + answers + tells - time.Second)
		b.stop()
		if n := len(b.engine.there); n != 1 || strings.Contains(b.logged(), "leaves the machine") {
			t.Errorf("the machine has %d runners, and the log has %s", n, b.logged())
		}
	})
}

// TestAStopAsksTheBookForWhomItFound too: a controller takes up the runner of an earlier one, whose
// job ends while the book takes nothing, and stops as soon as it is mended.
func TestAStopAsksTheBookForWhomItFound(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		b.queue(of, 5*time.Minute)
		b.pass(time.Minute)
		b.stop()
		b.begin(1)
		b.Book = halting{b.book, tick, make(chan struct{}, 1)} // It takes nothing from whoever is over.
		if err := b.serve(of); err != nil {
			t.Fatal(err)
		}
		b.run()
		b.pass(time.Minute)
		b.refuses(errDisk)
		b.pass(5*time.Minute + again/2)
		b.refuses(nil)
		b.stop()
		if all := b.open(); all[0].State != Removed || all[0].AbsentAtGitHubSince.IsZero() || strings.Contains(b.logged(), "the controller ends") {
			t.Errorf("the book has %+v, and the log has %s", all, b.logged())
		}
	})
}

// TestAStopLeavesNoStepWithoutTheOneBeforeIt: the book takes all but one as the controller stops.
// The next one finds how far the row came, and goes on from there.
func TestAStopLeavesNoStepWithoutTheOneBeforeIt(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		b.queue(of, 5*time.Minute)
		b.pass(2 * time.Minute)
		b.refuses(errDisk)
		b.pass(4 * time.Minute)
		b.refuses(nil)
		b.book.breaks("finished", errDisk)
		b.stop()
		if all := b.open(); len(all) != 1 || all[0].State != Registered || !all[0].AbsentAtGitHubSince.IsZero() {
			t.Errorf("the book has %+v", all)
		}
		if !strings.Contains(b.logged(), "that it is finished, that GitHub has no such runner, that it is removed") {
			t.Errorf("the log has %s", b.logged())
		}
	})
}

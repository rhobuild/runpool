// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestABookThatRefusesFillsNoLog, nor is it asked without rest: the log may be on the disk that is
// full. Each set has a runner that finished, whose place is not free, and two jobs that wait. They
// have a place for each, or one for all.
func TestABookThatRefusesFillsNoLog(t *testing.T) {
	const sets = 8
	for _, places := range []int64{3 * sets, sets + 1} {
		t.Run(fmt.Sprint(places), func(t *testing.T) {
			play(t, places, func(b *bench) {
				for id := range int64(sets) {
					b.set(id+1, 1).silent = true
				}
				b.run()
				each := func(lasts time.Duration) {
					for id := range int64(sets) {
						b.queue(b.hub.sets[id+1], lasts)
					}
				}
				each(5 * time.Minute)
				b.pass(4 * time.Minute)
				b.refuses(errDisk)
				b.pass(2 * time.Minute)
				each(time.Minute)
				each(time.Minute)
				b.pass(10 * time.Minute)
				told, asked := b.logged(), b.book.changes()
				if n := strings.Count(told, "could not all be counted or started"); n != sets {
					t.Errorf("that %d sets start nobody is told %d times", sets, n)
				}
				b.pass(time.Hour)
				if more := strings.TrimPrefix(b.logged(), told); more != "" {
					t.Errorf("in an hour in which nothing changed the log took %d lines, as %.500s", strings.Count(more, "\n"), more)
				}
				// For a step of each runner that finished, and for a row of each set.
				if n, most := b.book.changes()-asked, 2*sets*int(time.Hour/again); n > most {
					t.Errorf("the book was asked %d times in that hour, and at most %d were expected", n, most)
				}
			})
		})
	}
}

// TestATroubleThatIsOverIsToldAgain once it comes back.
func TestATroubleThatIsOverIsToldAgain(t *testing.T) {
	for _, call := range []string{"runners", "add"} {
		t.Run(call, func(t *testing.T) {
			play(t, 1, func(b *bench) {
				of := b.set(1, 1)
				b.run()
				for range 2 {
					b.book.breaks(call, errDisk)
					b.queue(of, time.Minute)
					b.pass(5 * time.Minute)
					b.book.breaks(call, nil)
					b.pass(10 * time.Minute)
				}
				if n := strings.Count(b.logged(), "could not all be counted or started"); n != 2 {
					t.Errorf("it is told %d times: %s", n, b.logged())
				}
			})
		})
	}
}

// TestABookThatIsReadByTurnsIsToldOnce while it refuses a row, since that trouble goes on.
func TestABookThatIsReadByTurnsIsToldOnce(t *testing.T) {
	play(t, 1, func(b *bench) {
		of := b.set(1, 1)
		b.run()
		b.book.breaks("add", errDisk)
		b.queue(of, time.Minute)
		b.pass(again)
		for range 20 {
			b.book.breaks("runners", errDisk)
			b.pass(2 * again)
			b.book.breaks("runners", nil)
			b.pass(2 * again)
		}
		if n := strings.Count(b.logged(), "read the runners"); n != 1 {
			t.Errorf("it is told %d times", n)
		}
	})
}

// TestATroubleIsToldOnceForEachReason, though they come by turns, and not without end when each is
// another one.
func TestATroubleIsToldOnceForEachReason(t *testing.T) {
	var of reasons
	n := 0
	for i := range 1000 {
		if of.news([]error{errDisk, errGone, context.DeadlineExceeded}[i%3]) {
			n++
		}
	}
	if n != 3 {
		t.Errorf("three reasons were told %d times", n)
	}
	for i := range 1000 {
		if of.news(errors.New(fmt.Sprint("the port ", i))) {
			n++
		}
	}
	if n != mostReasons {
		t.Errorf("%d reasons were told, and %d are the most", n, mostReasons)
	}
}

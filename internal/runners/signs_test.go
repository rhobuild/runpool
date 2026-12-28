// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// sign is a pass, or a part of one, of which somebody who works for a pool told.
type sign struct {
	at     time.Time
	failed error
}

// signs keeps those of the count and those of the look for runners. It comes before the pool runs.
func (b *bench) signs() (counted, looked *[]sign) {
	counted, looked = new([]sign), new([]sign)
	b.Passes = func(who string) func(error) {
		all := counted
		if strings.HasPrefix(who, "the look") {
			all = looked
		}
		return func(failed error) { *all = append(*all, sign{time.Now(), failed}) }
	}
	return counted, looked
}

// apart is the longest time between two signs, from a moment on and until now.
func apart(from time.Time, all []sign) (most time.Duration) {
	for _, one := range append(all, sign{at: time.Now()}) {
		most, from = max(most, one.at.Sub(from)), one.at
	}
	return most
}

// TestASignSaysWhatFails for as long as it does, however often the count is woken by others, and
// nothing once all is well.
func TestASignSaysWhatFails(t *testing.T) {
	play(t, 2, func(b *bench) {
		counted, looked := b.signs()
		refused, busy := b.set(1, 1), b.set(2, 1)
		b.run()
		goOn := func() {
			for second := range 140 {
				if second == 70 { // By now each of the two has begun a pass since the change.
					*counted, *looked = nil, nil
				}
				b.Heard(busy.set, 0, false)
				b.pass(time.Second)
			}
		}
		says := func(all []sign, want string) {
			t.Helper()
			for _, one := range all {
				if !strings.Contains(fmt.Sprint(one.failed), want) {
					t.Errorf("a sign says %v; want %q", one.failed, want)
				}
			}
			if len(all) == 0 {
				t.Errorf("there is no sign that says %q", want)
			}
		}
		b.book.breaks("runners", errDisk)
		goOn()
		says(*counted, "read the runners")
		b.book.breaks("runners", nil)
		b.book.breaks("add 1", errDisk)
		b.hub.is(func() { b.engine.fails = errGone })
		b.queue(refused, time.Minute)
		goOn()
		says(*counted, "write down a runner of the profile")
		says(*looked, "ask the machine what it has")
		b.book.breaks("add 1", nil)
		b.hub.is(func() { b.engine.fails = nil })
		goOn()
		says(*counted, "<nil>")
		says(*looked, "<nil>")
	})
}

// TestALongLookIsNoSilence, or the controller would end in the middle of it: what earlier ones left
// takes the machine 20 minutes to remove.
func TestALongLookIsNoSilence(t *testing.T) {
	play(t, 1, func(b *bench) {
		_, looked := b.signs()
		b.engine.clears = removes - time.Second
		for i := range 40 {
			b.engine.there[fmt.Sprint("left ", i)] = &container{}
		}
		began := time.Now()
		b.run()
		b.pass(20 * time.Minute)
		if left := len(b.engine.there); left != 0 || apart(began, *looked) > each {
			t.Errorf("two signs are %s apart, and the machine still has %d of them", apart(began, *looked), left)
		}
	})
}

// silent is a book that gives no answer when a runner is to be written down.
type silent struct{ Ledger }

func (silent) AddRunner(context.Context, Runner, Resources) (Runner, error) {
	<-time.After(5 * time.Second)
	return Runner{}, context.DeadlineExceeded
}

// TestALongCountIsNoSilence, or the controller would end in the middle of it: each of many sets has a job,
// and the book lets each of them wait.
func TestALongCountIsNoSilence(t *testing.T) {
	const sets = 60
	play(t, sets, func(b *bench) {
		counted, _ := b.signs()
		for id := range int64(sets) {
			b.queue(b.set(id+1, 1), time.Minute)
		}
		b.Book = silent{b.Book}
		began := time.Now()
		b.run()
		b.pass(time.Hour)
		b.stop() // It may be waiting for the book, and would tell of it while the signs are read.
		if most := apart(began, *counted); most > each+5*time.Second {
			t.Errorf("two signs are %s apart", most)
		}
	})
}

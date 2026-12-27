// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package hostnet

import (
	"context"
	"errors"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// hearing runs a test with somebody who hears, in a bubble. work is what he does at each
// call. calls gives how often he was called, and end ends the context and gives how the
// hearing ended.
func hearing(t *testing.T, work func(), test func(k *kernel, calls func() int, end func() error)) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	k, count, ended := &kernel{}, 0, make(chan error, 1)
	go func() {
		ended <- hear(ctx, k.open, func() {
			count++
			work()
		})
	}()
	synctest.Wait()
	test(k, func() int {
		synctest.Wait()
		return count
	}, func() error {
		cancel()
		asked := time.Now()
		err := <-ended
		if waited := time.Since(asked); waited > 0 {
			t.Errorf("it ends %s after its context", waited)
		}
		return err
	})
	if len(k.opened) != 1 || !k.opened[0].closed {
		t.Error("the socket stays open")
	}
}

func TestEachKindOfNewsIsHeard(t *testing.T) {
	synctest.Test(t, eachKindOfNews)
}

func eachKindOfNews(t *testing.T) {
	hearing(t, func() {}, func(k *kernel, calls func() int, end func() error) {
		// What changed before somebody listened made no news, so there is a call at once.
		if calls() != 1 {
			t.Errorf("there are %d calls before any news", calls())
		}
		want := 1
		for name, news := range map[string]struct {
			group int
			heard
		}{
			"a link comes":     {1, heard{part: part{text: said(16, 0, 0, make([]byte, 16))}}},
			"a link leaves":    {1, heard{part: part{text: said(17, 0, 0, make([]byte, 16))}}},
			"an address comes": {5, heard{part: part{text: said(20, 0, 9, held("9.9.9.9", "9.9.9.9/8"))}}},
			"a route leaves":   {7, heard{part: part{text: said(25, 0, 9, route(unicast, 254, "9.0.0.0/8"))}}},
			"a rule comes":     {8, heard{part: part{text: said(32, 0, 9, rule(100, 0, "9.0.0.0/8"))}}},
			"a next hop goes":  {32, heard{part: part{text: said(105, 0, 9, nextHop(10))}}},
			"some were lost":   {1, heard{err: syscall.ENOBUFS}},
			"one is cut":       {7, heard{part: part{text: said(24, 0, 9, nil)[:7], cut: true}}},
		} {
			<-time.After(pause) // After it, a piece of news is a call at once.
			k.tell(news.group, news.heard)
			want++
			if got := calls(); got != want {
				t.Fatalf("%s, and there are %d calls and not %d", name, got, want)
			}
		}
		<-time.After(pause)
		k.tell(1, heard{part: part{text: said(16, 0, 0, nil), sender: 77}})
		if got := calls(); got != want {
			t.Error("another program is heard as the kernel is")
		}
		if err := end(); err != nil {
			t.Errorf("it was told to end, and says %v", err)
		}
	})
}

// TestABurstIsOneCall: a thousand pieces of news come while the first call is at work. They
// leave the socket meanwhile, which has little room, and one call finds them all.
func TestABurstIsOneCall(t *testing.T) {
	synctest.Test(t, aBurst)
}

func aBurst(t *testing.T) {
	work := make(chan struct{})
	hearing(t, func() { <-work }, func(k *kernel, calls func() int, end func() error) {
		for range 1000 {
			k.tell(7, heard{part: part{text: said(24, 0, 0, nil)}})
		}
		if got := calls(); got != 1 {
			t.Errorf("there are %d calls at once", got)
		}
		if left := len(k.opened[0].parts); left > 0 {
			t.Errorf("%d pieces of news wait in the socket", left)
		}
		close(work)
		<-time.After(3 * pause)
		if got := calls(); got != 2 {
			t.Errorf("there are %d calls", got)
		}
		if err := end(); err != nil {
			t.Error(err)
		}
	})
}

// TestNewsThatNeverRestAreNoWorkThatNeverRests: a piece comes each millisecond for ten seconds.
// Between two calls there is a pause, and one call comes after the last piece.
func TestNewsThatNeverRestAreNoWorkThatNeverRests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var began, ended time.Time
		work := func() {
			if began = time.Now(); !ended.IsZero() && began.Sub(ended) < pause {
				t.Errorf("a call comes %s after another", began.Sub(ended))
			}
			<-time.After(5 * time.Millisecond)
			ended = time.Now()
		}
		hearing(t, work, func(k *kernel, calls func() int, end func() error) {
			var last time.Time
			for range 10_000 {
				<-time.After(time.Millisecond)
				last = time.Now()
				k.tell(1, heard{part: part{text: said(16, 0, 0, nil)}})
			}
			<-time.After(2 * pause)
			if got := calls(); got < 9 || began.Before(last) {
				t.Errorf("there are %d calls, and the last one was %s before the last news", got, last.Sub(began))
			}
			if err := end(); err != nil {
				t.Error(err)
			}
		})
	})
}

// TestNobodyIsCalledAfterTheEnd of the context, neither for what came before it nor at the
// beginning. Which of the two is seen first is drawn, so it is tried many times.
func TestNobodyIsCalledAfterTheEnd(t *testing.T) {
	for range 50 {
		synctest.Test(t, func(t *testing.T) {
			work := make(chan struct{})
			hearing(t, func() { <-work }, func(k *kernel, calls func() int, end func() error) {
				k.tell(7, heard{part: part{text: said(24, 0, 0, nil)}})
				go func() {
					synctest.Wait() // until the context has ended
					close(work)
				}()
				if err := end(); err != nil || calls() != 1 {
					t.Errorf("there are %d calls, and it ends with %v", calls(), err)
				}
			})
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if err := hear(ctx, (&kernel{}).open, func() { t.Error("it calls after the end") }); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestTheEndOfTheNewsIsAnError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k, ended := &kernel{}, make(chan error, 1)
		go func() { ended <- hear(t.Context(), k.open, func() {}) }()
		synctest.Wait()
		k.tell(1, heard{err: syscall.ENOTCONN})
		if err := <-ended; !errors.Is(err, syscall.ENOTCONN) {
			t.Errorf("it ends with %v", err)
		}
	})
}

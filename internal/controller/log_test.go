// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// slow is a log that writes a line once the test has seen it, until it is mended.
type slow struct {
	slog.Handler
	lines  chan string
	mended chan struct{}
}

func (l slow) Handle(ctx context.Context, r slog.Record) error {
	select {
	case l.lines <- r.Message:
	case <-l.mended:
	}
	return l.Handler.Handle(ctx, r)
}

func (l slow) WithAttrs(all []slog.Attr) slog.Handler {
	l.Handler = l.Handler.WithAttrs(all)
	return l
}

// free says whether a lock is free once nobody goes on any more: whoever logs a line then waits.
func free(lock *sync.Mutex) bool {
	synctest.Wait()
	if !lock.TryLock() {
		return false
	}
	lock.Unlock()
	return true
}

// TestALogThatHangsHoldsNoSet: whatever is being logged, nobody has the lock of all the sets.
func TestALogThatHangsHoldsNoSet(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		log := slow{s.log.Handler(), make(chan string), make(chan struct{})}
		s.log = slog.New(log)
		b, large, linux := s.begin(sized("large", 2), sized("linux", 1)), s.serving("large"), s.serving("linux")
		mend := s.store.Break(statetest.Writes, statetest.Never()) // So nobody waits for the lock beside who logs.
		go b.Serve(large)
		if is := free(&b.mu); <-log.lines != "a scale set takes no jobs" || !is {
			s.Fatalf("as the first line is logged the lock is free: %t", is)
		}
		// Each poll fails for as long as the log is asked, since one may be cut as its answer comes.
		heard := s.github.Break(simulator.Poll, simulator.Always(http.StatusNotImplemented))
		b.Serve(linux)
		said := map[string]bool{}
		for range 20 {
			is := free(&b.mu)
			select {
			case line := <-log.lines:
				if said[line] = true; !is {
					s.Errorf("the lock is held while %q is logged", line)
				}
			default:
				s.pass(20 * time.Second)
			}
		}
		for _, line := range []string{"a scale set is not heard as it should be",
			"the state does not take which profiles take no job here", "the state does not take when GitHub last answered"} {
			if !said[line] {
				s.Errorf("nobody logged that %s", line)
			}
		}
		heard()
		mend()
		close(log.mended)
		b.leave()
	})
}

// TestALogThatHangsHoldsNoCause: whoever says that no job may start waits for no line of the log.
func TestALogThatHangsHoldsNoCause(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		store := statetest.New(t)
		if err := store.Update(t.Context(), func(tx *state.Tx) error { return tx.CloseAdmission(diskLow, "9 MiB") }); err != nil {
			t.Fatal(err)
		}
		log := slow{slog.NewTextHandler(io.Discard, nil), make(chan string), make(chan struct{})}
		a := newAdmission(store.Store, func(bool) {}, slog.New(log))
		ctx, end := context.WithCancel(t.Context())
		var running sync.WaitGroup
		running.Go(func() { a.Run(ctx) })
		for _, line := range []string{"no job started on this machine as the last controller ended", "no job starts on this machine"} {
			is := free(&a.mu)
			if said := <-log.lines; said != line || !is {
				t.Errorf("%q is logged, and the lock is free: %t; want %q", said, is, line)
			}
		}
		close(log.mended)
		end()
		running.Wait()
	})
}

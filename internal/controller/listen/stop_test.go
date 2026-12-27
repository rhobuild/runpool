// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package listen

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

// TestAStopGivesNoJobToASessionThatCloses: a job that is queued from then on stays at GitHub,
// where another machine may have it, and so does the session of the next controller open.
func TestAStopGivesNoJobToASessionThatCloses(t *testing.T) {
	play(t, nil, func(w *world) {
		w.run()
		w.pass(time.Second)
		late := make(chan simulator.Run, 1)
		time.AfterFunc(time.Second, func() {
			late <- w.github.Queue(simulator.Job{Repository: repository, Labels: []string{label}})
		})
		if took, err := w.ends(); err != nil || took != 2*time.Second {
			w.Errorf("after %s: %v; want it over after 2s", took, err)
		}
		if w.pass(time.Hour); w.has(<-late) || w.number() != 0 {
			w.Error("a set that nobody hears was given a job")
		}
		for _, b := range w.github.Quiet() {
			w.Error(b)
		}
	})
}

// TestAStopWaitsForNothing but for what may have been done at GitHub already, and for that no
// more than some seconds.
func TestAStopWaitsForNothing(t *testing.T) {
	const second = time.Second
	refuses := simulator.Always(http.StatusBadGateway)
	for name, tc := range map[string]struct {
		does func(w *world)
		at   time.Duration // when the stop comes
		took time.Duration
		left int // the sessions that were closed
		want error
	}{
		"in a poll":                 {func(*world) {}, second, 2 * second, 1, nil},
		"in a rest":                 {func(w *world) { w.github.Break(simulator.Poll, simulator.Limited(1, time.Hour)) }, 3 * second, 2 * second, 1, nil},
		"in a rest with no session": {func(w *world) { w.github.Break(simulator.Open, refuses) }, second, 0, 0, githubactions.ErrFailed},
		"before the next session":   {func(w *world) { w.github.Break(simulator.Poll, simulator.Times(1, http.StatusForbidden)) }, second, 2 * second, 1, nil},
		"in an opening":             {func(w *world) { w.opensAfter(4 * second) }, second, 5 * second, 1, nil},
		"in an opening that hangs":  {func(w *world) { w.github.Break(simulator.Open, simulator.Never()) }, second, 5 * second, 0, errCut},
		"as a message is forgotten": {func(w *world) { w.queue(); w.github.Break(simulator.Acknowledge, simulator.Never()) }, second, 7 * second, 1, nil},
		"as a message is kept": {func(w *world) {
			w.queue()
			w.loop.Keep = func(ctx context.Context, _ githubactions.Update) error { <-ctx.Done(); return ctx.Err() }
		}, second, 6 * second, 1, nil},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(w *world) {
				tc.does(w)
				w.run()
				w.pass(tc.at)
				took, err := w.ends()
				if took != tc.took || !errors.Is(err, tc.want) || err == nil != (tc.want == nil) {
					w.Errorf("it was over after %s: %v; want “%v” after %s", took, err, tc.want, tc.took)
				}
				if n := len(w.asked(simulator.Close)); n != tc.left {
					w.Errorf("%d sessions were closed; want %d", n, tc.left)
				}
				if b := w.last(); b.Pass != (Pass{}) {
					w.Errorf("the last sign says %+v; want no session", b)
				}
				if log := w.told().log; errors.Is(err, context.Canceled) || strings.Contains(log, context.Canceled.Error()) {
					w.Errorf("what the stop ended was told as a failure: %v; the log is %s", err, log)
				}
			})
		})
	}
}

// TestTheLastSignSaysThatThereIsNoSession, and comes as the session begins to be left: the
// set may lose its place at once.
func TestTheLastSignSaysThatThereIsNoSession(t *testing.T) {
	for name, tc := range map[string]struct {
		does  func(w *world)
		signs int
	}{
		"in a poll": {func(*world) {}, 2}, // The poll that the stop ends has a sign of its own.
		"in a rest": {func(w *world) { w.github.Break(simulator.Poll, simulator.Limited(1, time.Minute)) }, 1},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(w *world) {
				tc.does(w)
				w.run()
				w.pass(3 * time.Second)
				before := len(w.told().beats)
				w.sound()
				if b, signs := w.last(), w.told().beats[before:]; len(signs) != tc.signs || b.Pass != (Pass{}) || b.at != 3*time.Second {
					w.Errorf("after the stop the signs were %+v; want %d, and the last one with no session, at once", signs, tc.signs)
				}
			})
		})
	}
}

// opensAfter has each opening take some time.
func (w *world) opensAfter(some time.Duration) {
	open := w.loop.Open
	w.loop.Open = func(ctx context.Context, last error) (Session, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(some):
			return open(ctx, last)
		}
	}
}

// TestAStopEndsWithNoAnswer: GitHub answers nothing any more, and the program ends in time.
func TestAStopEndsWithNoAnswer(t *testing.T) {
	play(t, nil, func(w *world) {
		w.queue()
		w.github.Break(simulator.Acknowledge, simulator.Never())
		w.run()
		w.pass(time.Second)
		w.github.Break(simulator.Everything, simulator.Never())
		if took, err := w.ends(); took != 15*time.Second || !errors.Is(err, githubactions.ErrNoAnswer) {
			w.Errorf("it was over after %s: %v; want “%v” after 15s", took, err, githubactions.ErrNoAnswer)
		}
	})
}

// TestASetGoesOnWithNoRoomUntilItIsLeft: it gets no more jobs, is heard for as long as its
// runners go on, and then its session is closed.
func TestASetGoesOnWithNoRoomUntilItIsLeft(t *testing.T) {
	play(t, nil, func(w *world) {
		first := w.queue()
		w.run()
		w.changes(0)
		second := w.queue()
		w.pass(24 * time.Hour)
		if b := w.last(); !w.has(first) || w.has(second) || !b.Open || !b.Heard || b.Failed != nil || time.Since(w.began)-b.at > time.Minute {
			w.Errorf("after a day the pass says %+v, and the set was given the second job: %t", b, w.has(second))
		}
		w.sound()
	})
}

// TestASetThatWasNeverServedIsLeftToo: nobody has a number for it, nor tells of another one.
func TestASetThatWasNeverServedIsLeftToo(t *testing.T) {
	play(t, nil, func(w *world) {
		w.loop.Room = func() (int, <-chan struct{}) { return 0, nil }
		run := w.queue()
		w.run()
		w.pass(time.Hour)
		if b := w.last(); w.has(run) || !b.Open || b.Failed != nil {
			w.Errorf("after an hour the pass says %+v, and the set was given a job: %t", b, w.has(run))
		}
		w.sound()
	})
}

// lasting is a session that says that it was closed as the time to do it is over.
type lasting struct{ Session }

func (s lasting) Close(ctx context.Context) error {
	err := s.Session.Close(ctx)
	<-ctx.Done()
	return err
}

// TestAStopThatEndsACloseOpensNothing, and says what ended the session that was closed.
func TestAStopThatEndsACloseOpensNothing(t *testing.T) {
	play(t, nil, func(w *world) {
		open := w.loop.Open
		w.loop.Open = func(ctx context.Context, last error) (Session, error) {
			s, err := open(ctx, last)
			return lasting{s}, err
		}
		w.github.Break(simulator.Poll, simulator.Times(1, http.StatusForbidden))
		w.run()
		w.pass(6 * time.Second)
		took, err := w.ends()
		if why := w.told().why; took != 5*time.Second || !errors.Is(err, githubactions.ErrRefused) || len(why) != 1 {
			w.Errorf("after %s and %d openings: %v; want “%v” after 5s and one", took, len(why), err, githubactions.ErrRefused)
		}
	})
}

// TestAStopBeforeTheFirstOpeningIsNoGoodEnd: GitHub was told nothing, and may still have the
// number of an earlier session.
func TestAStopBeforeTheFirstOpeningIsNoGoodEnd(t *testing.T) {
	play(t, nil, func(w *world) {
		w.began = time.Now()
		close(w.stop)
		if err := w.loop.Run(w.Context(), w.stop); err == nil || len(w.asked(simulator.Open)) != 0 {
			w.Errorf("it was over with %v after %d openings; want an error, and none", err, len(w.asked(simulator.Open)))
		}
	})
}

// TestTheEndOfTheContextLeavesEverything as it is, at once.
func TestTheEndOfTheContextLeavesEverything(t *testing.T) {
	for name, does := range map[string]func(w *world){
		"in a poll": func(*world) {},
		"in a rest": func(w *world) { w.github.Break(simulator.Poll, simulator.Limited(1, time.Hour)) },
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(w *world) {
				does(w)
				w.began = time.Now()
				ctx, end := context.WithCancel(w.Context())
				go func() { w.over <- w.loop.Run(ctx, w.stop) }()
				w.pass(time.Second)
				beats := len(w.told().beats)
				end()
				if err := <-w.over; !errors.Is(err, context.Canceled) || time.Since(w.began) != time.Second {
					w.Errorf("after %s: %v; want the end of the context at once", time.Since(w.began), err)
				}
				if n, more := len(w.asked(simulator.Close)), len(w.told().beats)-beats; n != 0 || more != 0 {
					w.Errorf("%d sessions were closed, and %d signs came after the end", n, more)
				}
			})
		})
	}
}

// TestTheEndOfTheContextIsToldBesideAStop too: whoever ended it has left nothing.
func TestTheEndOfTheContextIsToldBesideAStop(t *testing.T) {
	for range 50 {
		play(t, nil, func(w *world) {
			ctx, end := context.WithCancel(w.Context())
			end()
			close(w.stop)
			if err := w.loop.Run(ctx, w.stop); !errors.Is(err, context.Canceled) || len(w.told().beats) != 0 {
				w.Errorf("it was over with “%v” and the signs %+v; want the end of the context, and none", err, w.told().beats)
			}
		})
	}
}

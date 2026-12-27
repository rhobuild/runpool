// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package listen

import (
	"errors"
	"net/http"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

// TestASessionThatServesNoMoreIsReplaced: it is closed, whoever opens the next one is told why,
// and what the set has by then counts at once.
func TestASessionThatServesNoMoreIsReplaced(t *testing.T) {
	const second = time.Second
	for name, tc := range map[string]struct {
		route  simulator.Route
		fault  simulator.Fault
		breaks time.Duration // how long GitHub is broken
		want   error
		after  time.Duration
	}{
		"a lost one":         {simulator.Poll, simulator.Times(2, http.StatusUnauthorized), 0, githubactions.ErrSessionLost, 5 * second},
		"a refused one":      {simulator.Poll, simulator.Times(1, http.StatusForbidden), 0, githubactions.ErrRefused, 5 * second},
		"one with no answer": {simulator.Everything, simulator.Always(http.StatusBadGateway), 5*time.Minute + 4*second, githubactions.ErrFailed, 5*time.Minute + 5*second},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(w *world) {
				mend := w.github.Break(tc.route, tc.fault)
				if tc.breaks > 0 {
					mend() // The session has to open first.
				}
				w.run()
				if tc.breaks > 0 {
					w.changes(2)
					mend = w.github.Break(tc.route, tc.fault)
					w.changes(1) // It asks again now, and fails from here on.
					w.pass(tc.breaks)
					mend()
				}
				w.pass(tc.after - time.Since(w.began) - 1)
				if b := w.last(); b.Open || !errors.Is(b.Failed, tc.want) {
					w.Errorf("before the next opening the pass says %+v; want no session, and “%v”", b, tc.want)
				}
				w.queue()
				w.pass(1)
				at, why := w.asked(simulator.Open), w.told().why
				if !slices.Equal(at, []time.Duration{0, tc.after}) || len(why) != 2 || why[0] != nil || !errors.Is(why[1], tc.want) || !w.last().Open {
					w.Errorf("the openings came after %s and were told %v; want another one after %s, told “%v”", at, why, tc.after, tc.want)
				}
				if n := len(w.asked(simulator.Close)); n != 1 || w.number() != 1 {
					w.Errorf("%d sessions were closed, and the set has %d jobs; want 1 and 1", n, w.number())
				}
				w.sound()
			})
		})
	}
}

// TestASessionWhoseOffersAreRefusedIsReplaced when nothing more comes by it, and whoever opens
// the next one is told why.
func TestASessionWhoseOffersAreRefusedIsReplaced(t *testing.T) {
	for _, why := range []error{githubactions.ErrSessionLost, githubactions.ErrRefused} {
		play(t, nil, func(w *world) {
			w.answers(gives(githubactions.Update{ID: 7, Counted: true, AcquireError: why}, nil))
			w.run()
			if b := w.last(); b.Open || !errors.Is(b.Failed, why) {
				w.Errorf("the pass says %+v; want no session, and “%v”", b, why)
			}
			w.pass(7 * time.Second)
			if told := w.told().why; len(told) != 2 || !errors.Is(told[1], why) {
				w.Errorf("the openings were told %v; want “%v”", told, why)
			}
			w.sound()
		})
	}
}

// TestASessionThatNeverAnswersIsReplaced: the time of its first poll counts too. Four of 90s
// with 5s between them end 6m15s after the first one began.
func TestASessionThatNeverAnswersIsReplaced(t *testing.T) {
	play(t, nil, func(w *world) {
		w.github.Break(simulator.Poll, simulator.Never())
		w.run()
		w.pass(10 * time.Minute)
		if at, want := w.asked(simulator.Open), []time.Duration{0, 6*time.Minute + 20*time.Second}; !slices.Equal(at, want) {
			w.Errorf("the openings came after %s; want %s", at, want)
		}
	})
}

// TestASessionBeginsWithNothingOfTheLastOne, and three answers end one only when they come in a
// row and none of them says anything.
func TestASessionBeginsWithNothingOfTheLastOne(t *testing.T) {
	good := gives(githubactions.Update{ID: 7, Assigned: 1, Counted: true}, nil)
	fails := func(err error) answer { return gives(githubactions.Update{}, err) }
	bad, broken, failed, lost := fails(githubactions.ErrMalformed), fails(githubactions.ErrBroken), fails(githubactions.ErrFailed), fails(githubactions.ErrSessionLost)
	for name, tc := range map[string]struct {
		polls  []answer
		opened int
	}{
		"three useless answers, twice":           {[]answer{bad, bad, bad, bad, bad, bad}, 3},
		"two useless answers":                    {[]answer{bad, bad}, 1},
		"four with a good one between":           {[]answer{bad, bad, good, bad, bad}, 1},
		"four with another failure between":      {[]answer{bad, bad, failed, bad, bad}, 1},
		"three that broke the client":            {[]answer{broken, broken, broken}, 2},
		"a message, a lost session and it again": {[]answer{good, lost, good}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(w *world) {
				w.answers(tc.polls...)
				w.run()
				w.pass(40 * time.Second)
				if n := len(w.asked(simulator.Open)); n != tc.opened {
					w.Errorf("%d sessions were opened; want %d", n, tc.opened)
				}
				if slices.ContainsFunc(w.told().beats, func(b beat) bool { return errors.Is(b.Failed, errRepeated) }) {
					w.Error("a message of the last session was told as repeated")
				}
				w.sound()
			})
		})
	}
	t.Run("an outage", func(t *testing.T) {
		play(t, nil, func(w *world) {
			w.run()
			mend := w.github.Break(simulator.Everything, simulator.Always(http.StatusBadGateway))
			w.changes(2)
			w.pass(5*time.Minute + 2*time.Second)
			mend()
			w.github.Break(simulator.Poll, simulator.Times(1, http.StatusBadGateway))
			w.pass(time.Minute)
			if n := len(w.asked(simulator.Open)); n != 2 {
				w.Errorf("%d sessions were opened; want 2", n)
			}
			w.sound()
		})
	})
}

// TestFailuresThatAreFarApartAreNoOutage: GitHub held each poll between them until there was
// another room, as it does when it is well.
func TestFailuresThatAreFarApartAreNoOutage(t *testing.T) {
	play(t, nil, func(w *world) {
		w.run()
		for range 3 {
			w.github.Break(simulator.Poll, simulator.Times(1, http.StatusBadGateway))
			w.changes(3 - w.room)
			for range 10 {
				w.pass(35 * time.Second)
				w.changes(3 - w.room)
			}
		}
		if n := len(w.asked(simulator.Open)); n != 1 {
			w.Errorf("%d sessions were opened; want 1", n)
		}
		w.sound()
	})
}

// TestAnotherRoomEndsNoOutage: a poll that was ended early says nothing of GitHub.
func TestAnotherRoomEndsNoOutage(t *testing.T) {
	play(t, nil, func(w *world) {
		w.run()
		w.github.Break(simulator.Poll, simulator.Never())
		w.changes(2)
		w.pass(95 * time.Second)
		for range 80 {
			w.pass(3 * time.Second)
			w.changes(3 - w.room)
		}
		w.pass(2 * time.Minute)
		if n := len(w.asked(simulator.Open)); n != 2 {
			w.Errorf("%d sessions were opened; want 2", n)
		}
	})
}

// TestAShortOutageKeepsItsSession, and the place of the set, however long it is since GitHub
// had something to tell or failed before.
func TestAShortOutageKeepsItsSession(t *testing.T) {
	play(t, nil, func(w *world) {
		w.github.Break(simulator.Poll, simulator.Times(1, http.StatusBadGateway))
		w.run()
		w.pass(time.Minute)
		for range 200 { // Each poll is ended before it is answered.
			w.pass(3 * time.Second)
			w.changes(3 - w.room)
		}
		mend := w.github.Break(simulator.Everything, simulator.Always(http.StatusBadGateway))
		w.changes(1)
		w.pass(4 * time.Minute)
		mend()
		if b := w.last(); !b.Open || b.Heard || !errors.Is(b.Failed, githubactions.ErrFailed) {
			w.Errorf("during the outage a pass says %+v; want the session, and what fails", b)
		}
		w.pass(5 * time.Second)
		if w.queue(); w.number() != 1 || len(w.asked(simulator.Open)) != 1 {
			w.Errorf("after %d openings the set has %d jobs; want 1 and 1", len(w.asked(simulator.Open)), w.number())
		}
		w.sound()
	})
}

// TestAnotherRoomIsAnnouncedAtOnce, and the poll that it ends is no failure and says nothing
// of GitHub. No job is lost by it, whenever it comes.
func TestAnotherRoomIsAnnouncedAtOnce(t *testing.T) {
	play(t, nil, func(w *world) {
		w.room = 0
		w.run()
		run := w.queue()
		if w.has(run) {
			w.Error("a set with no room was given a job")
		}
		w.changes(1)
		beats := w.told().beats
		if beats[0].Pass != (Pass{Open: true, Heard: true}) {
			w.Errorf("the opening says %+v; want a session, by an answer", beats[0])
		}
		if n, ended := w.number(), beats[min(1, len(beats)-1)]; n != 1 || !w.has(run) || ended.Pass != (Pass{Open: true}) {
			w.Errorf("the set has %d jobs, and the poll that was ended says %+v; want 1, and no more than its session", n, ended)
		}
		for i := 2; i <= 200; i++ {
			w.queue()
			w.pass(time.Duration(i) * time.Millisecond)
			if w.changes(i); w.number() != i {
				w.Fatalf("the set has %d jobs; want %d", w.number(), i)
			}
		}
		if n := len(w.asked(simulator.Open)); n != 1 {
			w.Errorf("%d sessions were opened", n)
		}
		w.sound()
	})
}

// TestAnAnswerThatComesAsItsPollIsEndedCounts like any other, and the other room is announced
// at once all the same.
func TestAnAnswerThatComesAsItsPollIsEndedCounts(t *testing.T) {
	for name, tc := range map[string]struct {
		update githubactions.Update
		jobs   int
		kept   int
	}{
		"a message": {githubactions.Update{ID: 7, Assigned: 3, Counted: true}, 3, 1},
		"none":      {githubactions.Update{}, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(w *world) {
				w.answers(atItsEnd(tc.update))
				w.run()
				w.changes(2)
				if kept, forgot := len(w.told().kept), len(w.asked(simulator.Acknowledge)); kept != tc.kept || forgot != tc.kept || w.number() != tc.jobs {
					w.Errorf("%d messages were kept and %d forgotten, and the set has %d jobs; want %d, %d and %d", kept, forgot, w.number(), tc.kept, tc.kept, tc.jobs)
				}
				if at := w.asked(simulator.Poll); !slices.Equal(at, []time.Duration{0}) || !w.last().Heard {
					w.Errorf("GitHub was asked after %s, and the pass says %+v; want at once, by an answer", at, w.last())
				}
				w.sound()
			})
		})
	}
}

// TestAPollLeavesNothingBehind: a set is heard for months.
func TestAPollLeavesNothingBehind(t *testing.T) {
	play(t, nil, func(w *world) {
		w.run()
		before := runtime.NumGoroutine()
		w.pass(24 * time.Hour)
		if n := runtime.NumGoroutine(); n > before+10 {
			w.Errorf("there are %d goroutines a day later; there were %d", n, before)
		}
		w.sound()
	})
}

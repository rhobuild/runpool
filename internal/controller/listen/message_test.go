// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package listen

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

var errStore = errors.New("the store is full")

// TestAMessageLeavesTheSetWorking whatever it holds and whatever becomes of it: the number of
// its job is known in some seconds, the pass that had it says what failed, and the job after it
// is heard like any other. GitHub is left alone for a while when it is what failed, and not when
// the store is. A session is replaced to know a number that was lost, or when it is lost itself.
func TestAMessageLeavesTheSetWorking(t *testing.T) {
	const second = time.Second
	for name, tc := range map[string]struct {
		does   func(w *world)
		failed error
		known  time.Duration // until the number of the job is known
		opened int
		rests  bool
	}{
		"a good one": {func(*world) {}, nil, 0, 1, false},
		"one with no number": {func(w *world) { w.github.Break(simulator.Poll, simulator.Without(1, "statistics")) },
			errUncounted, 7 * second, 2, true},
		"an unknown one": {func(w *world) { w.github.Break(simulator.Poll, simulator.Without(1, "messageType")) },
			githubactions.ErrMalformed, 0, 1, false},
		"an unknown one with no number": {func(w *world) { w.github.Break(simulator.Poll, simulator.Without(1, "messageType", "statistics")) },
			githubactions.ErrMalformed, 7 * second, 2, true},
		"some with no id": {func(w *world) { w.github.Break(simulator.Poll, simulator.Without(3, "messageId")) },
			githubactions.ErrMalformed, 17 * second, 2, true},
		"one that the store refuses": {func(w *world) { w.loop.Keep = func(context.Context, githubactions.Update) error { return errStore } },
			errStore, 0, 1, false},
		"one that GitHub does not forget": {func(w *world) { w.github.Break(simulator.Acknowledge, simulator.Times(1, http.StatusNotImplemented)) },
			githubactions.ErrFailed, 0, 1, true},
		"one that GitHub never forgets": {func(w *world) { w.github.Break(simulator.Acknowledge, simulator.Always(http.StatusForbidden)) },
			githubactions.ErrRefused, 0, 1, true},
		"one whose session ends with it": {func(w *world) { w.github.Break(simulator.Acknowledge, simulator.Times(2, http.StatusUnauthorized)) },
			githubactions.ErrSessionLost, 0, 2, true},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(w *world) {
				w.room = 2
				tc.does(w)
				w.run()
				first := w.queue()
				failed, polls := w.last(), len(w.asked(simulator.Poll))
				if polls == 1 != tc.rests {
					w.Errorf("GitHub was asked %d times at once; want a rest: %t", polls, tc.rests)
				}
				w.pass(tc.known)
				if n := w.number(); n != 1 || !w.has(first) {
					w.Errorf("after %s the set has %d jobs; want 1", tc.known, n)
				}
				if !errors.Is(failed.Failed, tc.failed) || failed.Failed == nil != (tc.failed == nil) ||
					errors.Is(failed.Failed, errUncounted) != errors.Is(tc.failed, errUncounted) { // Nobody read what else it lacks.
					w.Errorf("the pass that had it said %+v; want “%v”", failed, tc.failed)
				}
				w.pass(20 * second)
				w.queue()
				if n, opened := w.number(), len(w.asked(simulator.Open)); n != 2 || opened != tc.opened {
					w.Errorf("the set has %d jobs after %d openings; want 2 after %d", n, opened, tc.opened)
				}
				w.sound()
			})
		})
	}
}

// TestAMessageThatComesAgainIsHandledAgain: its number may be another one by then, and that of
// an opening is told apart from both. GitHub is left alone for a while after it.
func TestAMessageThatComesAgainIsHandledAgain(t *testing.T) {
	play(t, nil, func(w *world) {
		w.answers(gives(githubactions.Update{ID: 7, Assigned: 3, Counted: true}, nil), gives(githubactions.Update{ID: 7, Assigned: 4, Counted: true}, nil))
		w.run()
		b, told, want := w.last(), w.told(), []number{{0, true}, {3, false}, {4, false}}
		if !slices.Equal(told.taken, want) || len(told.kept) != 2 || len(w.asked(simulator.Acknowledge)) != 2 || !b.Open || !errors.Is(b.Failed, errRepeated) {
			w.Errorf("the numbers are %v, and %d messages were kept: %+v; want %v, two of them, and the session with what is wrong", told.taken, len(told.kept), b, want)
		}
		w.pass(4 * time.Second)
		if n := len(w.asked(simulator.Poll)); n != 0 {
			w.Errorf("GitHub was asked %d times in 4s", n)
		}
		w.pass(time.Second)
		if w.queue(); w.number() != 1 || len(w.asked(simulator.Open)) != 1 {
			w.Errorf("the set has %d jobs after %d openings; want 1 after 1", w.number(), len(w.asked(simulator.Open)))
		}
		w.sound()
	})
}

// TestMessagesThatComeAgainByTurnsBringARest too, or GitHub would be asked with no end.
func TestMessagesThatComeAgainByTurnsBringARest(t *testing.T) {
	play(t, nil, func(w *world) {
		w.answers(slices.Repeat([]answer{gives(githubactions.Update{ID: 7, Counted: true}, nil), gives(githubactions.Update{ID: 8, Counted: true}, nil)}, 500)...)
		w.run()
		if n := len(w.told().kept); n != 3 {
			w.Errorf("%d messages came at once; want 3", n)
		}
	})
}

// TestNumbersThatBeginAgainAreToldOnce: only the first of them is no greater than the last.
func TestNumbersThatBeginAgainAreToldOnce(t *testing.T) {
	play(t, nil, func(w *world) {
		var polls []answer
		for _, id := range []int64{9, 3, 4, 5} {
			polls = append(polls, gives(githubactions.Update{ID: id, Counted: true}, nil))
		}
		w.answers(polls...)
		w.run()
		w.pass(5 * time.Second)
		told := w.told()
		if n := len(slices.DeleteFunc(slices.Clone(told.beats), func(b beat) bool { return !errors.Is(b.Failed, errRepeated) })); len(told.kept) != 4 || n != 2 {
			w.Errorf("%d messages came in 5s, and %d signs told of one that was repeated: %+v; want 4, and 2 with the end of its rest", len(told.kept), n, told.beats)
		}
		w.sound()
	})
}

// TestTheStoreGetsEachMessageWhole, and one that nobody could read with why.
func TestTheStoreGetsEachMessageWhole(t *testing.T) {
	play(t, nil, func(w *world) {
		w.answers(gives(githubactions.Update{ID: 7, Counted: true, Started: []githubactions.Job{{ID: "a"}}, Completed: []githubactions.Job{{ID: "b"}}}, nil),
			gives(githubactions.Update{ID: 8, Counted: true, Unread: githubactions.ErrMalformed}, nil))
		w.run()
		if kept := w.told().kept; len(kept) != 2 || len(kept[0].Started) != 1 || len(kept[0].Completed) != 1 || kept[1].ID != 8 || kept[1].Unread == nil {
			w.Errorf("the store was given %+v; want both messages", kept)
		}
		w.sound()
	})
}

// TestANumberThatIsLostLeavesTheOneBefore until another session says it: a set whose message
// could not be read has not lost its jobs.
func TestANumberThatIsLostLeavesTheOneBefore(t *testing.T) {
	play(t, nil, func(w *world) {
		w.answers(gives(githubactions.Update{ID: 7, Assigned: 3, Counted: true}, nil), gives(githubactions.Update{ID: 8, Unread: githubactions.ErrMalformed}, nil))
		w.run()
		if b := w.last(); w.number() != 3 || b.Open || !errors.Is(b.Failed, githubactions.ErrMalformed) {
			w.Errorf("the set has %d jobs, and the pass says %+v; want 3, and no session", w.number(), b)
		}
		w.pass(7 * time.Second)
		if n := len(w.asked(simulator.Open)); n != 2 || w.number() != 0 {
			w.Errorf("after %d openings the set has %d jobs; want what the second one says, 0", n, w.number())
		}
		w.sound()
	})
}

// TestTheNumberIsTakenBeforeTheStoreIsAsked, and the sign of life comes once all is done: a
// store that never answers has some seconds, and then the message is forgotten all the same.
func TestTheNumberIsTakenBeforeTheStoreIsAsked(t *testing.T) {
	play(t, nil, func(w *world) {
		var before int
		w.loop.Keep = func(ctx context.Context, _ githubactions.Update) error {
			before = w.number()
			<-ctx.Done()
			return ctx.Err()
		}
		w.github.Break(simulator.Acknowledge, simulator.Never())
		w.run()
		beats := len(w.told().beats)
		w.queue()
		if before != 1 {
			w.Errorf("as the store was asked the set had %d jobs; want 1", before)
		}
		w.pass(35*time.Second - 1)
		if len(w.told().beats) != beats {
			w.Errorf("a sign of life came at %s, before the work was over", w.last().at)
		}
		w.pass(1)
		b, forgot := w.last(), w.asked(simulator.Acknowledge)
		if b.at != 35*time.Second || !errors.Is(b.Failed, context.DeadlineExceeded) || !errors.Is(b.Failed, githubactions.ErrNoAnswer) || !b.Open || !b.Heard {
			w.Errorf("the pass said %+v; want both failures after 35s", b)
		}
		if !slices.Equal(forgot, []time.Duration{5 * time.Second}) {
			w.Errorf("GitHub was asked to forget the message after %s; want once, after 5s", forgot)
		}
	})
}

// TestTheOffersOfAMessageMayBeRefused: GitHub is left alone after it as after any other
// failure. When the poll ended because there is another room, that is why, and it is none.
func TestTheOffersOfAMessageMayBeRefused(t *testing.T) {
	ended := func(ctx context.Context) (githubactions.Update, error) {
		<-ctx.Done()
		return githubactions.Update{ID: 7, Assigned: 1, Counted: true, AcquireError: ctx.Err()}, nil
	}
	for name, tc := range map[string]struct {
		poll  answer
		want  error
		pause time.Duration
	}{
		"by GitHub":       {gives(githubactions.Update{ID: 7, Assigned: 1, Counted: true, AcquireError: githubactions.ErrFailed}, nil), githubactions.ErrFailed, 5 * time.Second},
		"by another room": {ended, nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(w *world) {
				w.answers(tc.poll)
				w.run()
				if tc.want == nil {
					w.changes(2)
				}
				passes := w.told().beats
				w.pass(tc.pause)
				at := w.asked(simulator.Poll)
				if len(passes) < 2 || !errors.Is(passes[1].Failed, tc.want) || passes[1].Failed == nil != (tc.want == nil) || !passes[1].Open || w.number() != 1 {
					w.Errorf("the set has %d jobs, and the passes were %+v; want 1, and “%v” with the session", w.number(), passes, tc.want)
				}
				if !slices.Equal(at, []time.Duration{tc.pause}) {
					w.Errorf("GitHub was asked after %s; want %s", at, tc.pause)
				}
				w.sound()
			})
		})
	}
}

// TestEachFailureIsLoggedOnce for as long as it is the same, also when a session opens
// between two of them, and again once a poll went well in between.
func TestEachFailureIsLoggedOnce(t *testing.T) {
	play(t, nil, func(w *world) {
		mend := w.github.Break(simulator.Poll, simulator.Always(http.StatusForbidden))
		w.run()
		w.pass(time.Minute)
		if n, log := len(w.asked(simulator.Open)), w.told().log; strings.Count(log, "\n") != 1 || n < 3 || !strings.Contains(log, "403") {
			w.Errorf("after %d openings the log is %s; want the refusal, once", n, log)
		}
		mend()
		w.pass(2 * time.Minute)
		w.github.Break(simulator.Poll, simulator.Times(1, http.StatusForbidden))
		w.pass(time.Minute)
		if log := w.told().log; strings.Count(log, "\n") != 2 {
			w.Errorf("the log is %s; want the refusal twice", log)
		}
		w.sound()
	})
}

// TestWhatFailsWithAMessageIsLoggedOnceToo, with GitHub's id of the request, and again once a
// message went well in between.
func TestWhatFailsWithAMessageIsLoggedOnceToo(t *testing.T) {
	play(t, nil, func(w *world) {
		w.room = 9
		fails := true
		w.loop.Keep = func(context.Context, githubactions.Update) error {
			if fails {
				return &githubactions.Error{Op: "keep it", Request: "E1B2:3F4A"}
			}
			return nil
		}
		w.run()
		for i, want := range []int{1, 1, 1, 2} {
			fails = i != 2
			w.queue()
			if log := w.told().log; strings.Count(log, "\n") != want || strings.Count(log, "E1B2:3F4A") != want {
				w.Errorf("after %d messages the log is %s; want %d lines, each with the request", i+1, log, want)
			}
		}
		w.sound()
	})
}

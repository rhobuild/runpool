// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package listen

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

// TestAnOpeningThatFindsNothingAsksLess each time, up to once in five minutes, and never stops:
// what is missing may come back. One good opening ends that. Any other failure has no part in it.
func TestAnOpeningThatFindsNothingAsksLess(t *testing.T) {
	const m = time.Minute
	for name, missing := range map[string]error{"no set": githubactions.ErrNotFound, "no group": githubactions.ErrNoGroup, "a refusal": githubactions.ErrRefused} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(w *world) {
				open, fails, tries := w.loop.Open, missing, []time.Duration{}
				w.loop.Open = func(ctx context.Context, last error) (Session, error) {
					var err error
					w.is(func() { tries, err = append(tries, time.Since(w.began)), fails })
					if err != nil {
						return nil, err
					}
					return open(ctx, last)
				}
				// from has the openings fail with an error from now on, or go well.
				from := func(err error) {
					w.is(func() { fails, tries = err, nil })
				}
				opens := func(until time.Duration, want ...time.Duration) {
					w.Helper()
					w.pass(until - time.Since(w.began))
					w.is(func() {
						if !slices.Equal(tries, want) {
							w.Errorf("the openings came after %s; want %s", tries, want)
						}
					})
				}
				w.run()
				want := []time.Duration{0, 5, 15, 35, 75, 155, 315, 615, 915, 1215, 1515, 1815, 2115, 2415, 2715, 3015, 3315}
				for i := range want {
					want[i] *= time.Second
				}
				opens(time.Hour, want...)
				from(githubactions.ErrFailed)
				opens(60*m+30*time.Second, 60*m+15*time.Second, 60*m+20*time.Second, 60*m+25*time.Second, 60*m+30*time.Second)
				from(missing)
				opens(60*m+40*time.Second, 60*m+35*time.Second)
				from(nil)
				opens(66*m, 65*m+35*time.Second)
				w.github.Break(simulator.Poll, simulator.Times(1, http.StatusForbidden))
				w.pass(m)
				from(missing)
				w.github.Break(simulator.Poll, simulator.Times(1, http.StatusForbidden))
				w.pass(2 * m)
				w.is(func() {
					if len(tries) < 3 || tries[1]-tries[0] != 5*time.Second || tries[2]-tries[1] != 10*time.Second {
						w.Errorf("after a good one the openings came after %s; want 5s and 10s between them", tries)
					}
				})
			})
		})
	}
}

// TestASessionThatDoesNotServeIsOpenedLess each time too: a credential may open sessions and
// hear nothing by them. The first one that serves ends that.
func TestASessionThatDoesNotServeIsOpenedLess(t *testing.T) {
	play(t, nil, func(w *world) {
		mend := w.github.Break(simulator.Poll, simulator.Always(http.StatusForbidden))
		w.run()
		w.pass(20 * time.Minute)
		at, want := w.asked(simulator.Open), []time.Duration{0, 5, 15, 35, 75, 155, 315, 615, 915}
		for i := range want {
			want[i] *= time.Second
		}
		if !slices.Equal(at, want) {
			w.Errorf("the openings came after %s; want %s", at, want)
		}
		mend()
		w.pass(5 * time.Minute)
		w.github.Break(simulator.Poll, simulator.Times(1, http.StatusForbidden))
		w.pass(time.Minute)
		at = w.asked(simulator.Open)
		if polls := w.asked(simulator.Poll); len(at) != len(want)+2 || !slices.Contains(polls, at[len(at)-1]-5*time.Second) {
			w.Errorf("after one that served the openings came after %s, and the polls after %s; want one more, 5s after it was refused", at[len(want):], polls[len(want):])
		}
		w.sound()
	})
}

// TestAMessageIsServiceToo, also when nothing else came by its session.
func TestAMessageIsServiceToo(t *testing.T) {
	good := gives(githubactions.Update{ID: 7, Assigned: 1, Counted: true}, nil)
	lost := gives(githubactions.Update{}, githubactions.ErrSessionLost)
	play(t, nil, func(w *world) {
		w.answers(good, lost, good, lost, good, lost)
		w.run()
		w.pass(time.Minute)
		if at, want := w.asked(simulator.Open), []time.Duration{0, 5 * time.Second, 10 * time.Second, 15 * time.Second}; !slices.Equal(at, want) {
			w.Errorf("the openings came after %s; want %s", at, want)
		}
		w.sound()
	})
}

// TestMessagesWithNoNumberAreOpenedForAtOnce, or nearly, however many come: each session served.
func TestMessagesWithNoNumberAreOpenedForAtOnce(t *testing.T) {
	play(t, nil, func(w *world) {
		w.answers(slices.Repeat([]answer{gives(githubactions.Update{ID: 7, Unread: githubactions.ErrMalformed}, nil)}, 3)...)
		w.run()
		w.pass(time.Minute)
		// Each is followed by a rest of 5s, and by a zero that GitHub holds for 2s.
		if at, want := w.asked(simulator.Open), []time.Duration{0, 7 * time.Second, 14 * time.Second, 21 * time.Second}; !slices.Equal(at, want) {
			w.Errorf("the openings came after %s; want %s", at, want)
		}
		w.sound()
	})
}

// TestASessionThatIsStillAnsweredIsLeftAtZero as it is replaced, or GitHub would go on giving
// the set jobs while no other one opens.
func TestASessionThatIsStillAnsweredIsLeftAtZero(t *testing.T) {
	for name, says := range map[string]simulator.Fault{
		"by a message with no number":      simulator.Without(1, "statistics"),
		"by three answers with no message": simulator.Without(3, "messageId"),
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(w *world) {
				w.room = 2
				w.github.Break(simulator.Poll, says)
				w.run()
				mend := w.github.Break(simulator.Open, simulator.Always(http.StatusBadGateway))
				w.queue()
				w.pass(time.Minute)
				late := w.queue()
				if w.has(late) {
					w.Error("no session is open, and GitHub gave the set another job")
				}
				mend()
				if w.pass(time.Minute); !w.has(late) || w.number() != 2 {
					w.Errorf("the set has %d jobs once it is heard again; want 2", w.number())
				}
				w.sound()
			})
		})
	}
}

// TestASessionThatIsLostIsNotLeftAtZero: GitHub has it no more, so another one opens at once.
func TestASessionThatIsLostIsNotLeftAtZero(t *testing.T) {
	play(t, nil, func(w *world) {
		w.github.Break(simulator.Acknowledge, simulator.Times(2, http.StatusUnauthorized))
		w.run()
		w.queue()
		w.pass(time.Minute)
		if at, want := w.asked(simulator.Open), []time.Duration{0, 5 * time.Second}; !slices.Equal(at, want) {
			w.Errorf("the openings came after %s; want %s", at, want)
		}
		w.sound()
	})
}

// TestASessionThatWasLeftAtZeroIsSilent when it does not close, or GitHub would keep it for as
// long as it is told zero, and refuse the next one.
func TestASessionThatWasLeftAtZeroIsSilent(t *testing.T) {
	play(t, nil, func(w *world) {
		w.github.Break(simulator.Poll, simulator.Without(1, "statistics"))
		mend := w.github.Break(simulator.Close, simulator.Always(http.StatusNotImplemented))
		w.run()
		w.queue()
		w.pass(2 * time.Minute)
		if at, want := w.asked(simulator.Open), []time.Duration{0, 67 * time.Second}; !slices.Equal(at, want) {
			w.Errorf("the openings came after %s; want %s", at, want)
		}
		if polls := w.asked(simulator.Poll); !slices.Equal(polls[:3], []time.Duration{0, 5 * time.Second, 67 * time.Second}) {
			w.Errorf("GitHub was asked after %s; want a message, zero, and nothing until the next session", polls)
		}
		mend()
		w.sound()
	})
}

// TestASessionThatDoesNotCloseIsClosedAgain before another one opens, which GitHub refuses
// while it has it. After a minute it has let it go, so a close that never works stops no opening.
func TestASessionThatDoesNotCloseIsClosedAgain(t *testing.T) {
	every := func(until time.Duration) (at []time.Duration) {
		for next := 5 * time.Second; next <= until; next += 5 * time.Second {
			at = append(at, next)
		}
		return at
	}
	for name, tc := range map[string]struct {
		fault  simulator.Fault
		closed []time.Duration
		opened time.Duration
	}{
		"once":                       {simulator.Times(1, http.StatusNotImplemented), every(10 * time.Second), 10 * time.Second},
		"never":                      {simulator.Always(http.StatusNotImplemented), every(time.Minute), 65 * time.Second},
		"though GitHub did close it": {simulator.Done(1, http.StatusNotImplemented), every(10 * time.Second), 10 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(w *world) {
				w.github.Break(simulator.Poll, simulator.Times(1, http.StatusForbidden))
				mend := w.github.Break(simulator.Close, tc.fault)
				w.run()
				w.pass(2 * time.Minute)
				opened, closed := w.asked(simulator.Open), w.asked(simulator.Close)
				if !slices.Equal(opened, []time.Duration{0, tc.opened}) || !slices.Equal(closed, tc.closed) {
					w.Errorf("the openings came after %s and the closes after %s; want the second one after %s, and the closes after %s", opened, closed, tc.opened, tc.closed)
				}
				mend()
				w.sound()
			})
		})
	}
}

// TestAStopLeavesASessionThatDidNotClose too.
func TestAStopLeavesASessionThatDidNotClose(t *testing.T) {
	play(t, nil, func(w *world) {
		w.github.Break(simulator.Poll, simulator.Times(1, http.StatusForbidden))
		w.github.Break(simulator.Close, simulator.Times(1, http.StatusNotImplemented))
		w.run()
		w.pass(8 * time.Second)
		w.sound()
	})
}

// TestGitHubMayAskToWaitAsASessionCloses, and nothing is opened until then.
func TestGitHubMayAskToWaitAsASessionCloses(t *testing.T) {
	play(t, nil, func(w *world) {
		w.github.Break(simulator.Poll, simulator.Times(1, http.StatusForbidden))
		w.github.Break(simulator.Close, simulator.Limited(1, 14*time.Minute))
		w.run()
		w.pass(10 * time.Minute)
		if b := w.last(); b.Open || !errors.Is(b.Failed, githubactions.ErrLimited) {
			w.Errorf("the pass says %+v; want no session, and “%v”", b, githubactions.ErrLimited)
		}
		w.pass(5 * time.Minute)
		if at, want := w.asked(simulator.Open), []time.Duration{0, 14*time.Minute + 5*time.Second}; !slices.Equal(at, want) {
			w.Errorf("the openings came after %s; want %s", at, want)
		}
		w.sound()
	})
}

// TestAClosedSessionIsForgotten: it is not closed again, and a stop has nothing to leave.
func TestAClosedSessionIsForgotten(t *testing.T) {
	play(t, nil, func(w *world) {
		w.github.Break(simulator.Poll, simulator.Times(1, http.StatusForbidden))
		w.run()
		w.github.Break(simulator.Open, simulator.Always(http.StatusNotImplemented))
		w.pass(30 * time.Second)
		took, err := w.ends()
		if n := len(w.asked(simulator.Close)); n != 1 || took != 0 || !errors.Is(err, githubactions.ErrFailed) {
			w.Errorf("it was closed %d times, and the loop was over after %s: %v; want once, and why no other one opened at once", n, took, err)
		}
	})
}

// TestWhoOpensIsToldTheLastFailure, whatever ended the session or did not open one.
func TestWhoOpensIsToldTheLastFailure(t *testing.T) {
	play(t, nil, func(w *world) {
		w.answers(gives(githubactions.Update{ID: 7, Unread: githubactions.ErrMalformed}, nil))
		open, fails := w.loop.Open, []error{nil, githubactions.ErrFailed, githubactions.ErrRefused}
		var why []error
		w.loop.Open = func(ctx context.Context, last error) (Session, error) {
			why = append(why, last)
			if n := len(why) - 1; n < len(fails) && fails[n] != nil {
				return nil, fails[n]
			}
			return open(ctx, last)
		}
		w.run()
		w.pass(time.Minute)
		if want := []error{nil, githubactions.ErrMalformed, githubactions.ErrFailed, githubactions.ErrRefused}; !slices.EqualFunc(why, want, errors.Is) {
			w.Errorf("the openings were told %v; want %v", why, want)
		}
		w.sound()
	})
}

// TestTheNumberOfAnOpeningIsWrittenDown, since no message has to come after it. None is no number:
// GitHub may say so of a set with jobs. It is taken first, since the store may be slow. What the
// store refuses is told, and the session serves.
func TestTheNumberOfAnOpeningIsWrittenDown(t *testing.T) {
	for name, says := range map[string]struct {
		none bool
		kept []githubactions.Update
	}{"one": {false, []githubactions.Update{{Assigned: 1, Counted: true}}}, "none": {true, nil}} {
		t.Run(name, func(t *testing.T) {
			play(t, func(b *simulator.Behavior) { b.OpensAtZero = says.none }, func(w *world) {
				full := errors.New("the disk is full")
				var kept []githubactions.Update // of the openings, which are no message
				w.loop.Keep = func(_ context.Context, u githubactions.Update) error {
					if u.ID != 0 {
						return nil
					}
					kept = append(kept, u)
					if taken := w.told().taken; taken[len(taken)-1] != (number{u.Assigned, true}) {
						w.Errorf("before the number of an opening was written down only %+v were taken", taken)
					}
					return full
				}
				w.run() // Its set has no job yet.
				w.queue()
				w.github.Break(simulator.Poll, simulator.Times(1, http.StatusForbidden))
				w.changes(2)
				w.pass(again)
				if n := len(w.asked(simulator.Open)); n != 2 || !reflect.DeepEqual(kept, says.kept) {
					w.Errorf("%d openings had %+v written down; want %+v by two", n, kept, says.kept)
				}
				if b := w.last(); !b.Open || errors.Is(b.Failed, full) == says.none {
					w.Errorf("the second opening says %+v", b)
				}
				w.sound()
			})
		})
	}
}

// slow is a session that takes long to close.
type slow struct{ Session }

func (s slow) Close(ctx context.Context) error {
	<-time.After(29 * time.Second)
	return s.Session.Close(ctx)
}

// TestAnOpeningHasThreeMinutes, which are those of its six calls, and the close of the session
// before it takes nothing from them.
func TestAnOpeningHasThreeMinutes(t *testing.T) {
	play(t, nil, func(w *world) {
		w.opensAfter(3*time.Minute - 1)
		open := w.loop.Open
		w.loop.Open = func(ctx context.Context, last error) (Session, error) {
			s, err := open(ctx, last)
			return slow{s}, err
		}
		w.github.Break(simulator.Poll, simulator.Times(1, http.StatusForbidden))
		w.run()
		if w.pass(3 * time.Minute); !w.told().beats[0].Open {
			w.Errorf("an opening that took a little less says %+v", w.told().beats[0])
		}
		w.pass(5*time.Second + 29*time.Second + 3*time.Minute) // a rest, the close and another one
		if b := w.last(); !b.Open {
			w.Errorf("the one after a slow close says %+v", b)
		}
	})
	play(t, nil, func(w *world) {
		w.opensAfter(time.Hour)
		w.run()
		if w.pass(3 * time.Minute); w.last().at != 3*time.Minute || !errors.Is(w.last().Failed, context.DeadlineExceeded) {
			w.Errorf("one that takes an hour says %+v; want its end after 3m", w.last())
		}
	})
}

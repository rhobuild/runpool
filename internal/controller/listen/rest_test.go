// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package listen

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

// TestGitHubIsLeftAloneAfterAFailure, for as long as it asks when that is longer, and within a
// minute and an hour when it is a limit. Meanwhile the loop gives a sign each minute, with what
// failed. The set keeps the session that it has, unless GitHub would not keep it for so long:
// then another one opens, which says what jobs came meanwhile.
func TestGitHubIsLeftAloneAfterAFailure(t *testing.T) {
	const second, day = time.Second, 24 * time.Hour
	for name, tc := range map[string]struct {
		route simulator.Route
		fault simulator.Fault
		want  error
		pause time.Duration
	}{
		"a poll":                       {simulator.Poll, simulator.Times(1, http.StatusBadGateway), githubactions.ErrFailed, 5 * second},
		"an opening":                   {simulator.Open, simulator.Times(1, http.StatusBadGateway), githubactions.ErrFailed, 5 * second},
		"another session":              {simulator.Open, simulator.Times(1, http.StatusConflict), githubactions.ErrSessionConflict, 10 * second},
		"a limit of a poll":            {simulator.Poll, simulator.Limited(1, 14*time.Minute), githubactions.ErrLimited, 14 * time.Minute},
		"a limit of an opening":        {simulator.Open, simulator.Limited(1, 14*time.Minute), githubactions.ErrLimited, 14 * time.Minute},
		"a limit of two minutes":       {simulator.Poll, simulator.Limited(1, 2*time.Minute), githubactions.ErrLimited, 2 * time.Minute},
		"a limit that does not say it": {simulator.Poll, simulator.Limited(1, 0), githubactions.ErrLimited, time.Minute},
		"a short limit":                {simulator.Poll, simulator.Limited(1, second), githubactions.ErrLimited, time.Minute},
		"a limit of a day":             {simulator.Poll, simulator.Limited(1, day), githubactions.ErrLimited, time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(w *world) {
				w.github.Break(tc.route, tc.fault)
				w.run()
				w.pass(tc.pause - 1)
				signs, open := w.told().beats, tc.route == simulator.Poll && tc.pause <= time.Minute
				if tc.route == simulator.Poll {
					signs = signs[1:]
				}
				for i, b := range signs {
					if b.at != time.Duration(i)*time.Minute || !errors.Is(b.Failed, tc.want) || b.Open != open || b.Heard {
						w.Errorf("a sign of life is %+v; want “%v”, a minute after the one before", b, tc.want)
					}
				}
				if want := int((tc.pause - 1) / time.Minute); len(signs) != want+1 {
					w.Errorf("%d signs of life came in %s; want %d", len(signs), tc.pause, want+1)
				}
				if at := w.asked(tc.route); len(at) != 1 {
					w.Errorf("GitHub was asked after %s; want nothing for %s", at, tc.pause)
				}
				w.queue()
				w.pass(1)
				if at := w.asked(tc.route); len(at) < 2 || at[1] != tc.pause || !w.last().Open || w.number() != 1 {
					w.Errorf("GitHub was asked after %s, and the set has %d jobs: %+v; want it once more after %s, and 1", at, w.number(), w.last(), tc.pause)
				}
				if n, kept := len(w.asked(simulator.Close)) == 0, open || tc.route == simulator.Open; n != kept {
					w.Errorf("the session was kept: %t; want %t", n, kept)
				}
				w.sound()
			})
		})
	}
}

// TestGitHubMayAskToWaitWithNoLimit, in any answer, and however its error reaches the loop.
func TestGitHubMayAskToWaitWithNoLimit(t *testing.T) {
	asks := func(d time.Duration) error { return &githubactions.Error{Op: "wait for a message", RetryAfter: d} }
	for name, tc := range map[string]struct {
		poll answer
		want time.Duration
	}{
		"longer than ours":     {gives(githubactions.Update{}, asks(time.Minute)), time.Minute},
		"shorter than ours":    {gives(githubactions.Update{}, asks(time.Second)), 5 * time.Second},
		"wrapped":              {gives(githubactions.Update{}, fmt.Errorf("by a proxy: %w", asks(time.Minute))), time.Minute},
		"as it ends a session": {gives(githubactions.Update{ID: 7, Counted: true, AcquireError: errors.Join(githubactions.ErrRefused, asks(time.Minute))}, nil), time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(w *world) {
				w.answers(tc.poll)
				w.run()
				w.pass(2 * time.Minute)
				if at := w.asked(simulator.Poll); at[0] != tc.want {
					w.Errorf("GitHub was asked after %s; want %s", at[0], tc.want)
				}
				w.sound()
			})
		})
	}
	t.Run("an opening", func(t *testing.T) {
		play(t, nil, func(w *world) {
			var at []time.Duration
			w.loop.Open = func(context.Context, error) (Session, error) {
				at = append(at, time.Since(w.began))
				return nil, errors.Join(githubactions.ErrRefused, asks(time.Minute))
			}
			w.run()
			if w.pass(time.Minute); !slices.Equal(at, []time.Duration{0, time.Minute}) {
				w.Errorf("the openings came after %s; want 0s and 1m", at)
			}
		})
	})
}

// TestAnEmptyAnswerThatComesAtOnceIsFollowedByARest, or a GitHub that holds no poll would be
// asked with no end. The signs of life of a rest do not say that GitHub answered.
func TestAnEmptyAnswerThatComesAtOnceIsFollowedByARest(t *testing.T) {
	play(t, func(b *simulator.Behavior) { b.Hold = time.Millisecond }, func(w *world) {
		w.run()
		w.pass(time.Minute)
		if n := len(w.asked(simulator.Poll)); n > 13 || n < 10 {
			w.Errorf("GitHub was asked %d times in a minute", n)
		}
		heard := 0
		for _, b := range w.told().beats {
			if b.Heard {
				heard++
			}
		}
		if n := len(w.asked(simulator.Open)) + len(w.asked(simulator.Poll)); heard > n {
			w.Errorf("%d signs of life say that GitHub answered, and it was asked %d times", heard, n)
		}
		w.sound()
	})
}

// TestAPollThatIsHeldForAsLongAsARestNeedsNone, or a proxy that ends each one early would leave
// the set with nobody who listens for a part of the time.
func TestAPollThatIsHeldForAsLongAsARestNeedsNone(t *testing.T) {
	for hold, next := range map[time.Duration]time.Duration{4 * time.Second: 9 * time.Second, 6 * time.Second: 6 * time.Second} {
		play(t, func(b *simulator.Behavior) { b.Hold = hold }, func(w *world) {
			w.run()
			w.pass(12 * time.Second)
			if at := w.asked(simulator.Poll); at[1] != next {
				w.Errorf("with polls of %s the second one came after %s; want %s", hold, at[1], next)
			}
			w.sound()
		})
	}
}

// TestASignOfLifeComesInFourMinutes, also when GitHub limits a session until it is given up,
// closes it late or never says that it did, and never opens another one. The longest silence is
// that of a close and of an opening after it.
func TestASignOfLifeComesInFourMinutes(t *testing.T) {
	for name, tc := range map[string]struct {
		does    func(w *world)
		longest time.Duration
	}{
		"never closed": {func(w *world) { w.github.Break(simulator.Close, simulator.Never()) }, 3 * time.Minute},
		"closed late":  {func(*world) {}, 3*time.Minute + 29*time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			play(t, nil, func(w *world) {
				open, opened := w.loop.Open, 0
				w.loop.Open = func(ctx context.Context, last error) (Session, error) {
					if opened++; opened == 1 {
						s, err := open(ctx, last)
						return slow{s}, err
					}
					<-ctx.Done()
					return nil, ctx.Err()
				}
				w.github.Break(simulator.Poll, simulator.Limited(100, time.Minute))
				tc.does(w)
				w.run()
				w.pass(time.Hour)
				signs, longest := append(slices.Clone(w.told().beats), beat{at: time.Hour}), time.Duration(0)
				for i, b := range signs[1:] {
					longest = max(longest, b.at-signs[i].at)
				}
				if longest != tc.longest || opened < 10 {
					w.Errorf("the longest silence was %s, and there were %d openings in an hour; want %s, and 10", longest, opened, tc.longest)
				}
			})
		})
	}
}

// TestASignOfLifeThatHangsHasSomeSeconds, and none beyond the end of the loop.
func TestASignOfLifeThatHangsHasSomeSeconds(t *testing.T) {
	play(t, nil, func(w *world) {
		w.queue()
		w.github.Break(simulator.Acknowledge, simulator.Never())
		w.loop.Beat = func(ctx context.Context, _ Pass) { <-ctx.Done() }
		w.run()
		w.pass(5*time.Second - 1)
		if n := len(w.asked(simulator.Poll)); n != 0 {
			w.Errorf("GitHub was asked %d times before the sign of the opening ended", n)
		}
		w.pass(time.Second) // The message is there, and GitHub does not forget it.
		if n := len(w.asked(simulator.Poll)); n != 1 {
			w.Errorf("GitHub was asked %d times once it had its 5s; want 1", n)
		}
		w.github.Break(simulator.Everything, simulator.Never())
		if took, err := w.ends(); took != 15*time.Second || !errors.Is(err, githubactions.ErrNoAnswer) {
			w.Errorf("it was over after %s: %v; want “%v” after 15s", took, err, githubactions.ErrNoAnswer)
		}
	})
}

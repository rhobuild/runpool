// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/simulated"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/questions"
)

// refusing is a GitHub that makes no set for some of the first rounds.
type refusing struct {
	*simulated.Place
	left chan struct{}
}

var errRefused = errors.New(http.StatusText(http.StatusBadGateway))

func (r refusing) Set(ctx context.Context, at place.Address, asked place.Set) (*scaleset.RunnerScaleSet, error) {
	select {
	case <-r.left:
		return nil, errRefused
	default:
		return r.Place.Set(ctx, at, asked)
	}
}

// TestALostRoundIsAskedAgain: a fifth of the rounds may be lost, which the answer tells, and
// with more there is none.
func TestALostRoundIsAskedAgain(t *testing.T) {
	for name, test := range map[string]struct {
		refused int
		answers bool
	}{"two of ten": {2, true}, "three of ten": {3, false}} {
		t.Run(name, func(t *testing.T) {
			answer, err := ask(t, "raise-delivers", 10, func(t *testing.T) place.Place {
				r := refusing{Place: simulated.New(t, simulator.Measured()), left: make(chan struct{}, test.refused)}
				for range test.refused {
					r.left <- struct{}{}
				}
				return r
			})
			if !test.answers {
				if !errors.Is(err, errRefused) {
					t.Errorf("it gave %+v and %v; want why there is no answer", answer, err)
				}
				return
			}
			told := slices.ContainsFunc(answer.Saw, func(said string) bool { return strings.HasPrefix(said, "2 of 12 rounds gave nothing to judge") })
			if err != nil || !answer.Holds || !told || len(answer.Amiss) != 2 || !errors.Is(answer.Amiss[1], errRefused) {
				t.Errorf("it gave %+v and %v; want a yes that tells of the two", answer, err)
			}
		})
	}
}

// loses has GitHub give the first job to nobody in so many rounds.
func loses(rounds int64) func(*other) {
	return func(o *other) {
		var begun atomic.Int64
		o.takes = func(job place.Job) []place.Job {
			if job.Name == "job 1" && begun.Add(1) <= rounds {
				job.RunsOn = nobodys
			}
			return []place.Job{job}
		}
	}
}

// both does two things to a GitHub.
func both(one, two func(*other)) func(*other) {
	return func(o *other) {
		one(o)
		two(o)
	}
}

// refusesAfter has GitHub refuse one kind of call for good, from some time after the jobs of
// a run are made.
func refusesAfter(route simulator.Route, after time.Duration) func(*other) {
	return func(o *other) {
		o.made = func(place.Batch, []place.Job) {
			time.AfterFunc(after, func() { o.GitHub.Break(route, simulator.Always(http.StatusNotImplemented)) })
		}
	}
}

// givesOneMore has GitHub assign six jobs for the number 5, and refuse every poll with that
// number after it.
func givesOneMore(o *other) {
	var polls atomic.Int64
	via := announcing(func(number string) string { return map[string]string{"2": "2", "5": "6"}[number] })(o.Via)
	o.Via = by(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get(scaleset.HeaderScaleSetMaxCapacity) == "5" && polls.Add(1) > 1 {
			return refusal(r, http.StatusNotImplemented), nil
		}
		return via.RoundTrip(r)
	})
}

// TestAWrongRoundCounts: whatever is refused after a round saw a job go wrong, and however long
// GitHub took. A round that is dropped for that would be asked again, and the answer be a yes.
func TestAWrongRoundCounts(t *testing.T) {
	const labels, number, waits = "labels-choose-the-set", "number-is-kept", "label-before-its-set"
	takes := func(begins, lasts time.Duration) func(*other) {
		return func(o *other) { o.begins, o.lasts = begins, lasts }
	}
	noCancel := func(o *other) { o.cancels = errRefused }
	noClose := func(o *other) { o.GitHub.Break(simulator.Close, simulator.Always(http.StatusNotImplemented)) }
	answers(t, map[string]asked{
		"its run is made at once":         {labels, 5, otherwise(loses(1)), no, "[s]: 4 of 5 jobs"},
		"its run takes 155 s":             {labels, 5, otherwise(both(loses(1), takes(0, 155*time.Second))), no, "[s]: 4 of 5 jobs"},
		"its run takes 400 s, and lapses": {labels, 5, otherwise(both(loses(1), takes(0, 400*time.Second))), no, "[s]: 4 of 5 jobs"},
		"its run is not cancelled":        {labels, 5, otherwise(both(loses(1), noCancel)), no, "[s]: 4 of 5 jobs"},
		"its sessions are not closed":     {labels, 5, otherwise(both(loses(1), noClose)), no, "[s]: 4 of 5 jobs"},
		"its polls are refused later": {labels, 1, otherwise(both(twice, refusesAfter(simulator.Poll, time.Second))), no,
			"[s]: 0 of 1 jobs went as they have to, 1 more than once\n"},
		"one job alone was seen by then": {waits, 1, otherwise(both(allGoToTheFirst, refusesAfter(simulator.Poll, 31*time.Second))), no,
			"0 of 1 jobs went to the new set in 6m0s, 0 later, 0 never, and 1 to another"},
		"more than the number, then 501":    {number, 1, otherwise(givesOneMore), no, "6 with 5"},
		"none is wrong, and none is closed": {labels, 5, otherwise(both(noCancel, noClose)), yes, "[s]: 5 of 5 jobs"},
	})
}

// TestAWrongRoundCountsWhenMostAreLost: there is no yes then, and a no says how many were lost.
func TestAWrongRoundCountsWhenMostAreLost(t *testing.T) {
	answer, err := ask(t, "labels-choose-the-set", 20, otherwise(both(loses(1), func(o *other) {
		var made atomic.Int64
		via := o.Via
		o.Via = by(func(r *http.Request) (*http.Response, error) {
			if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/runnerscalesets") && made.Add(1) > 32 {
				return refusal(r, http.StatusNotImplemented), nil // each round makes four
			}
			return via.RoundTrip(r)
		})
	})))
	told := slices.ContainsFunc(answer.Saw, func(said string) bool { return strings.HasPrefix(said, "8 of 16 rounds gave nothing to judge") })
	if err != nil || answer.Holds || !told || len(answer.Amiss) != 8 {
		t.Errorf("it gave %+v and %v; want a no that tells of the eight that were lost", answer, err)
	}
}

// TestNoTryIsHidden: a call that is refused loses its round, whatever it is for. The
// client would repeat it, and its wait would be read as GitHub's.
func TestNoTryIsHidden(t *testing.T) {
	for _, route := range []simulator.Route{simulator.Poll, simulator.Acknowledge} {
		t.Run(string(route), func(t *testing.T) {
			var g *simulator.GitHub
			answer, err := ask(t, "raise-delivers", 1, func(t *testing.T) place.Place {
				at := simulated.New(t, simulator.Measured())
				g = at.GitHub
				g.Break(route, simulator.Times(1, http.StatusBadGateway))
				return at
			})
			if err != nil || !answer.Holds || len(answer.Amiss) != 1 {
				t.Fatalf("it gave %+v and %v; want a yes that tells of the call", answer, err)
			}
			sets := 0
			for _, call := range g.Calls() {
				if call.Route == simulator.Create {
					sets++
				}
			}
			if sets != 2 {
				t.Errorf("it made %d sets; want 2, one for the round that was lost", sets)
			}
		})
	}
}

// TestWhatARoundLeavesIsTold: each run that GitHub would not cancel, and no session, since
// one refusal does not keep the rest from its end.
func TestWhatARoundLeavesIsTold(t *testing.T) {
	for question, runs := range map[string]int{"labels-choose-the-set": 1, "a-word-of-github": 2} {
		t.Run(question, func(t *testing.T) {
			var at *other
			answer, err := ask(t, question, 1, func(t *testing.T) place.Place {
				at = doing(t, simulator.Measured(), func(o *other) { o.cancels = errRefused })
				return at
			})
			if err != nil || len(answer.Amiss) != runs || !errors.Is(answer.Amiss[0], errRefused) || at.opened() != 0 {
				t.Errorf("it gave %+v and %v, and left %d sessions; want an answer that tells of %d runs alone", answer, err, at.opened(), runs)
			}
		})
	}
}

// TestTheSetsOfAnAddressShareAClient: each one begins with requests that count for the App,
// and an answer that decides makes some hundred sets.
func TestTheSetsOfAnAddressShareAClient(t *testing.T) {
	var at *other
	answer, err := ask(t, "labels-choose-the-set", 1, func(t *testing.T) place.Place {
		at = doing(t, simulator.Measured(), func(*other) {})
		return at
	})
	if err != nil || len(at.sets) != 4 || at.clients != 1 {
		t.Errorf("it gave %+v and %v, with %d clients for %d sets; want one for four", answer, err, at.clients, len(at.sets))
	}
}

// TestALostRoundEndsAtOnce: one set of four hears that its poll is refused, and the others do
// not go on until their time is over.
func TestALostRoundEndsAtOnce(t *testing.T) {
	var took time.Duration
	_, err := ask(t, "labels-choose-the-set", 1, func(t *testing.T) place.Place {
		begun := time.Now()
		t.Cleanup(func() { took = time.Since(begun) })
		at := simulated.New(t, simulator.Measured())
		var polls atomic.Int64
		via := at.Via
		at.Via = by(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get(scaleset.HeaderScaleSetMaxCapacity) != "" && polls.Add(1)%4 == 1 {
				return refusal(r, http.StatusNotImplemented), nil
			}
			return via.RoundTrip(r)
		})
		return at
	})
	if err == nil || took > time.Second {
		t.Errorf("it gave %v after %s; want no answer, at once", err, took)
	}
}

// TestAnAnswerThatHasNoMoreTimeIsNone: what had not come by then may have come later.
func TestAnAnswerThatHasNoMoreTimeIsNone(t *testing.T) {
	for _, q := range questions.All {
		for name, lasts := range map[string]time.Duration{"soon": time.Second, "in the middle": 90 * time.Second} {
			t.Run(q.Name+" "+name, func(t *testing.T) {
				answer, err := askFor(t, lasts, q.Name, 1, otherwise(runsOn(func(place.RunsOn) place.RunsOn { return nobodys })))
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("it gave %+v and %v; want that its time was over", answer, err)
				}
			})
		}
	}
}

// TestAQuestionKeepsToItsLanes: with more rounds at once than there are lanes, or with none,
// it is not asked. With no round at all, nothing would be wrong, and that is no yes.
func TestAQuestionKeepsToItsLanes(t *testing.T) {
	for _, q := range questions.All {
		for _, asked := range []struct{ rounds, lanes int }{{1, 0}, {1, questions.Lanes + 1}, {0, 1}} {
			q.Lanes = asked.lanes
			if answer, err := q.Ask(t.Context(), nil, asked.rounds); err == nil {
				t.Errorf("%s gave %+v for %d rounds in %d lanes", q.Name, answer, asked.rounds, asked.lanes)
			}
		}
	}
}

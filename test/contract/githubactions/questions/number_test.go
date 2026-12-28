// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/simulated"
)

// onceLowered gives another number for the few that a set announces after the many.
func onceLowered(to string) func(number string) string {
	lowered := false
	return func(number string) string {
		lowered = lowered || number == "5"
		if lowered && number == "2" {
			return to
		}
		return number
	}
}

// TestEachHalfOfTheNumberIsToldApart: whoever reads a no knows whether GitHub gave
// more than the number or took jobs back, and how many.
func TestEachHalfOfTheNumberIsToldApart(t *testing.T) {
	saw := func(at func(*testing.T) place.Place) (more, fewer string) {
		answer, err := ask(t, "number-is-kept", 1, at)
		if err != nil || len(answer.Saw) != 2 {
			t.Fatalf("it gave %+v and %v, want what each half showed", answer, err)
		}
		return answer.Saw[0], answer.Saw[1]
	}
	assigned := func(jobs int) func(*testing.T) place.Place { return tells(map[string]int{"totalAssignedJobs": jobs}) }
	none, noneBack := saw(measured(as))
	one, oneNoneBack := saw(assigned(6))
	two, twoNoneBack := saw(announces(onceLowered("7")))
	if one == none || two == none || two == one || oneNoneBack != noneBack || twoNoneBack != noneBack {
		t.Errorf("with jobs over the number it told %q for one and %q for two, and then %q and %q", one, two, oneNoneBack, twoNoneBack)
	}
	oneNoneMore, oneBack := saw(assigned(4))
	twoNoneMore, twoBack := saw(assigned(3))
	if oneBack == noneBack || twoBack == noneBack || twoBack == oneBack || oneNoneMore != none || twoNoneMore != none {
		t.Errorf("with jobs taken back it told %q for one and %q for two, and before %q and %q", oneBack, twoBack, oneNoneMore, twoNoneMore)
	}
}

// TestTheWorstRoundIsTold: and not the last one. Ten rounds go at once, and the eleventh,
// after them, is as it has to be.
func TestTheWorstRoundIsTold(t *testing.T) {
	answer, err := ask(t, "number-is-kept", 11, func(t *testing.T) place.Place {
		at := tells(map[string]int{"totalAssignedJobs": 3})(t).(*simulated.Place)
		begun, fewer, honest := time.Now(), at.Via, at.GitHub.Transport(t)
		at.Via = by(func(r *http.Request) (*http.Response, error) {
			if time.Since(begun) > 100*time.Second { // the ten take a minute and a half
				return honest.RoundTrip(r)
			}
			if r.Header.Get(scaleset.HeaderScaleSetMaxCapacity) == "5" {
				r = r.Clone(r.Context())
				r.Header.Set(scaleset.HeaderScaleSetMaxCapacity, "6")
			}
			return fewer.RoundTrip(r)
		})
		return at
	})
	if err != nil || len(answer.Saw) != 2 || !strings.Contains(answer.Saw[0], "6 with 5") || !strings.HasSuffix(answer.Saw[1], "lost was 3") {
		t.Errorf("it gave %+v and %v, want the 6 jobs and the 3 lost of the first ten rounds", answer, err)
	}
}

// lingering is a GitHub that makes the jobs of a run at once, and tells so later.
type lingering struct {
	*simulated.Place
	lasts time.Duration
}

// tellsLate is a GitHub whose messages arrive some time after it assigned their jobs.
func tellsLate(late time.Duration, at *simulated.Place) *simulated.Place {
	via := at.Via
	at.Via = by(func(r *http.Request) (*http.Response, error) {
		answer, err := via.RoundTrip(r)
		if err != nil || r.Header.Get(scaleset.HeaderScaleSetMaxCapacity) == "" {
			return answer, err
		}
		select {
		case <-r.Context().Done():
			return nil, errors.Join(r.Context().Err(), answer.Body.Close())
		case <-time.After(late):
			return answer, nil
		}
	})
	return at
}

func (l lingering) Queue(ctx context.Context, in place.Address, jobs ...place.Job) (place.Batch, error) {
	batch, err := l.Place.Queue(ctx, in, jobs...)
	synctest.Sleep(l.lasts)
	return batch, err
}

// TestAJobThatWentBackByItselfIsNoAnswer: GitHub takes it from the set after 300.4 s,
// whatever the set announces. The numbers take a minute and a half of each round.
func TestAJobThatWentBackByItselfIsNoAnswer(t *testing.T) {
	for name, test := range map[string]struct {
		lasts   time.Duration
		late    time.Duration
		answers bool
	}{
		"a round of 295 s":                    {205 * time.Second, 0, true},
		"a round of 305 s":                    {215 * time.Second, 0, false},
		"one of 285 s from the first message": {195 * time.Second, 20 * time.Second, false},
		"one whose first two come again":      {255 * time.Second, 0, false}, // while it announces five
	} {
		t.Run(name, func(t *testing.T) {
			answer, err := ask(t, "number-is-kept", 1, func(t *testing.T) place.Place {
				return lingering{tellsLate(test.late, simulated.New(t, simulator.Measured())), test.lasts}
			})
			if (err == nil) != test.answers || answer.Holds != test.answers {
				t.Errorf("it gave %+v and %v, want an answer: %t", answer, err, test.answers)
			}
		})
	}
}

// refuses makes GitHub refuse the calls of one kind from the poll that announces the
// many on.
func refuses(route simulator.Route) func(*testing.T) place.Place {
	return func(t *testing.T) place.Place {
		at := simulated.New(t, simulator.Measured())
		via := at.Via
		at.Via = by(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get(scaleset.HeaderScaleSetMaxCapacity) == "5" {
				at.GitHub.Break(route, simulator.Always(http.StatusNotImplemented))
			}
			return via.RoundTrip(r)
		})
		return at
	}
}

// TestARoundThatLosesACallIsNoAnswer: and neither is one whose reading tells no number.
func TestARoundThatLosesACallIsNoAnswer(t *testing.T) {
	for name, at := range map[string]func(*testing.T) place.Place{
		"the jobs of the raise are not acknowledged": refuses(simulator.Acknowledge),
		"the lower number is refused":                announces(onceLowered("none")),
		"the reading is refused":                     refuses(simulator.Find),
		"the reading tells no number":                tells(nil),
	} {
		t.Run(name, func(t *testing.T) {
			if answer, err := ask(t, "number-is-kept", 1, at); err == nil {
				t.Errorf("it gave %+v; want no answer", answer)
			}
		})
	}
}

// TestARunThatEndedSaysNothingOfANumber: a set loses its jobs with it, and one that waits
// never comes.
func TestARunThatEndedSaysNothingOfANumber(t *testing.T) {
	for question, after := range map[string]time.Duration{
		"reading-at-zero": 2 * time.Second, "raise-delivers": 10 * time.Second, "number-is-kept": 80 * time.Second,
	} {
		t.Run(question, func(t *testing.T) {
			answer, err := ask(t, question, 1, func(t *testing.T) place.Place {
				behavior := simulator.Measured()
				behavior.RaiseDelivers = question != "raise-delivers" // or the job would come before the end
				return doing(t, behavior, endsTheRun(after))
			})
			if err == nil || !strings.Contains(err.Error(), "the job 1 ended, and no machine had had it") {
				t.Errorf("it gave %+v and %v; want that the job ended", answer, err)
			}
		})
	}
}

// TestARaiseIsAskedAfterEachWait: a job may be forgotten only once it has waited for long.
func TestARaiseIsAskedAfterEachWait(t *testing.T) {
	for waited, rounds := range map[time.Duration]int{30 * time.Second: 11, time.Minute: 21, 2 * time.Minute: 31} {
		t.Run(waited.String(), func(t *testing.T) {
			answer, err := ask(t, "raise-delivers", rounds, otherwise(func(o *other) {
				o.Via = announcing(func(number string) string {
					o.mu.Lock()
					defer o.mu.Unlock()
					if number == "1" && time.Since(o.last) >= waited {
						return "0"
					}
					return number
				})(o.Via)
			}))
			if err != nil || answer.Holds || !strings.Contains(answer.Saw[0], "raises of") || strings.Contains(answer.Saw[0], "2m0s") {
				t.Errorf("it gave %+v and %v; want a no, and no time of a job that never came", answer, err)
			}
		})
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/simulated"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/questions"
)

// ask gives the answer of a simulated GitHub to the question of a name.
func ask(t *testing.T, name string, rounds int, at func(*testing.T) place.Place) (questions.Answer, error) {
	t.Helper()
	return askFor(t, 24*time.Hour, name, rounds, at)
}

// askFor is ask with another time for the answer.
func askFor(t *testing.T, lasts time.Duration, name string, rounds int, at func(*testing.T) place.Place) (answer questions.Answer, err error) {
	t.Helper()
	for _, q := range questions.All {
		if q.Name != name {
			continue
		}
		synctest.Test(t, func(t *testing.T) {
			ctx, done := context.WithTimeout(t.Context(), lasts)
			defer done()
			answer, err = q.Ask(ctx, at(t), rounds)
		})
		t.Log(answer.Saw, err)
		return answer, err
	}
	t.Fatalf("there is no question %s", name)
	return answer, nil
}

func measured(change func(*simulator.Behavior)) func(*testing.T) place.Place {
	return func(t *testing.T) place.Place {
		behavior := simulator.Measured()
		change(&behavior)
		return simulated.New(t, behavior)
	}
}

func as(*simulator.Behavior) {}

// TestTheSimulatedGitHubIsAsked: each answer that it gives today, and that of one
// which does otherwise.
func TestTheSimulatedGitHubIsAsked(t *testing.T) {
	for _, test := range []struct {
		name, question string
		rounds         int
		at             func(*testing.T) place.Place
		holds          bool
	}{
		{"a reading tells the number", "reading-at-zero", 3, measured(as), true},
		{"a raise delivers", "raise-delivers", 12, measured(as), true},
		{"a raise loses what waited", "raise-delivers", 3, measured(func(b *simulator.Behavior) { b.RaiseDelivers = false }), false},
		{"the number is kept", "number-is-kept", 3, measured(as), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			answer, err := ask(t, test.question, test.rounds, test.at)
			if err != nil {
				t.Fatal(err)
			}
			if answer.Holds != test.holds || len(answer.Saw) == 0 {
				t.Errorf("it gave %+v, want one that holds: %t", answer, test.holds)
			}
		})
	}
}

// by is a call that a test changes on its way.
type by func(*http.Request) (*http.Response, error)

func (b by) RoundTrip(r *http.Request) (*http.Response, error) { return b(r) }

// changed is a measured GitHub whose calls pass by a test first.
func changed(change func(via http.RoundTripper) by) func(*testing.T) place.Place {
	return func(t *testing.T) place.Place {
		at := simulated.New(t, simulator.Measured())
		at.Via = change(at.Via)
		return at
	}
}

// announces changes the number of each poll before GitHub reads it.
func announces(to func(number string) string) func(*testing.T) place.Place {
	return changed(announcing(to))
}

func announcing(to func(number string) string) func(via http.RoundTripper) by {
	return func(via http.RoundTripper) by {
		return func(r *http.Request) (*http.Response, error) {
			if number := r.Header.Get(scaleset.HeaderScaleSetMaxCapacity); number != "" {
				r = r.Clone(r.Context())
				r.Header.Set(scaleset.HeaderScaleSetMaxCapacity, to(number))
			}
			return via.RoundTrip(r)
		}
	}
}

// raises makes some raises take a time.
func raises(slow int, takes time.Duration) func(*testing.T) place.Place {
	var begun atomic.Int64
	return changed(func(via http.RoundTripper) by {
		return func(r *http.Request) (*http.Response, error) {
			if r.Header.Get(scaleset.HeaderScaleSetMaxCapacity) == "1" && begun.Add(1) <= int64(slow) {
				<-time.After(takes)
			}
			return via.RoundTrip(r)
		}
	})
}

// tells makes GitHub say other numbers of a set that is read, or none.
func tells(numbers map[string]int) func(*testing.T) place.Place {
	return changed(func(via http.RoundTripper) by {
		return func(r *http.Request) (*http.Response, error) {
			answer, err := via.RoundTrip(r)
			if err != nil || r.Method != http.MethodGet || !strings.HasSuffix(path.Dir(r.URL.Path), "/runnerscalesets") {
				return answer, err
			}
			var set map[string]any
			if err := errors.Join(json.NewDecoder(answer.Body).Decode(&set), answer.Body.Close()); err != nil {
				return nil, err
			}
			delete(set, "statistics")
			if numbers != nil {
				set["statistics"] = numbers
			}
			body, err := json.Marshal(set)
			answer.Body, answer.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
			return answer, err
		}
	})
}

// TestTheRuleOfEachQuestion: what each one takes for a yes, and for a no.
func TestTheRuleOfEachQuestion(t *testing.T) {
	for _, test := range []struct {
		name, question string
		rounds         int
		at             func(*testing.T) place.Place
		holds          bool
	}{
		{"a reading tells no number", "reading-at-zero", 1, tells(nil), false},
		{"a reading tells the number of before", "reading-at-zero", 1, tells(map[string]int{"totalAssignedJobs": 0}), false},
		{"a reading shows the job that waits too", "reading-at-zero", 1,
			tells(map[string]int{"totalAssignedJobs": 1, "totalAvailableJobs": 1}), true},
		{"one raise of 10 takes 4 s", "raise-delivers", 10, raises(1, 4*time.Second), true},
		{"two raises of 10 take 4 s", "raise-delivers", 10, raises(2, 4*time.Second), false},
		{"one raise of 10 takes 11 s", "raise-delivers", 10, raises(1, 11*time.Second), false},
		{"one job more than each number", "number-is-kept", 1, announces(func(number string) string {
			return map[string]string{"2": "3", "5": "6"}[number]
		}), false},
		{"one job more with the first number alone", "number-is-kept", 1, announces(func(number string) string {
			return map[string]string{"2": "3", "5": "5"}[number]
		}), false},
		{"one job more once the number is lower", "number-is-kept", 1, announces(onceLowered("6")), false},
		{"one job fewer once the number is lower", "number-is-kept", 1, tells(map[string]int{"totalAssignedJobs": 4}), false},
		{"one job more that only a reading tells", "number-is-kept", 1, tells(map[string]int{"totalAssignedJobs": 6}), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if answer, err := ask(t, test.question, test.rounds, test.at); err != nil || answer.Holds != test.holds {
				t.Errorf("it gave %+v and %v, want one that holds: %t", answer, err, test.holds)
			}
		})
	}
}

// heard is a GitHub that looks, when a job is queued, whether its set has announced a
// number.
type heard struct {
	*simulated.Place
	*testing.T
}

func (h heard) Queue(ctx context.Context, in place.Address, jobs ...place.Job) (place.Batch, error) {
	if !slices.ContainsFunc(h.GitHub.Calls(), func(c simulator.Call) bool { return c.Route == simulator.Poll }) {
		h.Error("the job was queued before its set announced 0")
	}
	return h.Place.Queue(ctx, in, jobs...)
}

func TestTheJobOfARaiseIsQueuedUnderZero(t *testing.T) {
	answer, err := ask(t, "raise-delivers", 1, func(t *testing.T) place.Place {
		return heard{simulated.New(t, simulator.Measured()), t}
	})
	if err != nil || !answer.Holds {
		t.Errorf("it gave %+v and %v", answer, err)
	}
}

// busy is a GitHub that takes a minute and a half to make the jobs of a run, and may refuse
// every poll meanwhile.
type busy struct {
	*simulated.Place
	*testing.T
	refuses bool
}

func (b busy) Queue(ctx context.Context, in place.Address, jobs ...place.Job) (place.Batch, error) {
	if b.refuses {
		defer b.GitHub.Break(simulator.Poll, simulator.Always(http.StatusBadGateway))()
	}
	begun, polls := time.Now(), map[string]int{}
	synctest.Sleep(90 * time.Second)
	for _, c := range b.GitHub.Calls() {
		switch {
		case c.Route == simulator.Open:
			polls[c.Set] = 0
		case c.Route == simulator.Poll && !c.At.Before(begun):
			polls[c.Set]++
		}
	}
	for set, polled := range polls {
		if !b.refuses && polled < 2 { // GitHub holds each one for 50 s
			b.Errorf("the set %s polled %d times while its jobs were made; want its session never silent", set, polled)
		}
	}
	return b.Place.Queue(ctx, in, jobs...)
}

// TestASessionIsNotSilentWhileJobsAreMade: and a poll that is refused then loses its round
// too.
func TestASessionIsNotSilentWhileJobsAreMade(t *testing.T) {
	for _, q := range questions.All {
		if q.Name == "label-before-its-set" {
			continue // its jobs are made while there is no set for them
		}
		for name, refuses := range map[string]bool{q.Name: false, q.Name + " with no poll": true} {
			t.Run(name, func(t *testing.T) {
				answer, err := ask(t, q.Name, 1, func(t *testing.T) place.Place {
					return busy{simulated.New(t, simulator.Measured()), t, refuses}
				})
				if (err != nil) != refuses {
					t.Errorf("it gave %+v and %v", answer, err)
				}
			})
		}
	}
}

// slow is a GitHub whose sets hear late of the jobs of a run, or only of some. The run tells
// of all from the beginning.
type slow struct {
	*simulated.Place
	most int
	late time.Duration
}

func (s slow) Queue(ctx context.Context, in place.Address, jobs ...place.Job) (place.Batch, error) {
	waiting := slices.Clone(jobs)
	for i := range waiting {
		waiting[i].RunsOn = nobodys
	}
	batch, err := s.Place.Queue(ctx, in, waiting...)
	time.AfterFunc(s.late, func() {
		for _, job := range jobs[:min(s.most, len(jobs))] {
			s.GitHub.Queue(jobOf(batch, job))
		}
	})
	return batch, err
}

// nobodys is what a job asks for that nobody will be given.
var nobodys = place.RunsOn{Labels: []string{"nobody-holds-this"}}

// jobOf is one more job of a run.
func jobOf(batch place.Batch, job place.Job) simulator.Job {
	return simulator.Job{Of: simulator.Run(batch.Run), Repository: "acme/repository-a", Name: job.Name,
		Labels: job.RunsOn.Labels, Group: job.RunsOn.Group, Lasts: job.Lasts}
}

// TestASlowGitHubGivesNoAnswer: what it does late is not what was asked of it.
func TestASlowGitHubGivesNoAnswer(t *testing.T) {
	for _, test := range []struct {
		name, question string
		most           int
		late           time.Duration
	}{
		{"a job is queued after the raise", "raise-delivers", 1, 9 * time.Second},
		{"fewer jobs come than the number", "number-is-kept", 4, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			answer, err := ask(t, test.question, 1, func(t *testing.T) place.Place {
				return slow{simulated.New(t, simulator.Measured()), test.most, test.late}
			})
			if err == nil {
				t.Errorf("it gave %+v; want no answer", answer)
			}
		})
	}
	t.Run("the token of the queue ends before the raise", func(t *testing.T) {
		answer, err := ask(t, "raise-delivers", 1, measured(func(b *simulator.Behavior) { b.QueueTokenLife = 3 * time.Second }))
		if err == nil {
			t.Errorf("it gave %+v; want no answer", answer)
		}
	})
}

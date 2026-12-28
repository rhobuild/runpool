// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package live_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/live"
)

const (
	aTurn  = 3500 * time.Millisecond // from one call to the next
	aToken = "POST api.github.com/app/installations/5/access_tokens"
)

// tooMany refuses a request and names the seconds that GitHub wants to wait.
func tooMany(seconds string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", seconds)
		w.WriteHeader(http.StatusTooManyRequests)
	}
}

// look asks for the jobs of a run.
func (g *github) look(p *live.Place) error {
	_, err := p.Jobs(g.Context(), place.Batch{Run: 41, In: place.RepositoryA})
	return err
}

// after tells how long after a moment GitHub had each request.
func (g *github) after(moment time.Time) []time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	var all []time.Duration
	for _, one := range g.asked {
		if !one.at.Before(moment) {
			all = append(all, one.at.Sub(moment))
		}
	}
	return all
}

// The parts of a measurement run side by side, and share what GitHub gives one
// App in an hour.
func TestCallsAreOneTurnApart(t *testing.T) {
	bubble(t, func(g *github) {
		p, begun := g.place(), time.Now()
		var all sync.WaitGroup
		for range 4 {
			all.Go(func() {
				if err := g.look(p); err != nil {
					g.Error(err)
				}
			})
		}
		all.Wait()
		if got, want := g.after(begun), []time.Duration{0, aTurn, 2 * aTurn, 3 * aTurn}; !slices.Equal(got, want) {
			g.Errorf("GitHub was asked after %v; want %v", got, want)
		}
	})
}

// Whoever asks again has to wait behind those that ask for the first time, and one that
// leaves takes no turn.
func TestCallsGoInTheOrderInWhichTheyCame(t *testing.T) {
	bubble(t, func(g *github) {
		p, begun := g.place(), time.Now()
		var all sync.WaitGroup
		for run := range int64(5) {
			all.Go(func() {
				ctx, end := context.WithCancel(g.Context())
				defer end()
				if run == 2 {
					time.AfterFunc(aTurn, end)
				}
				for range 3 {
					if _, err := p.Jobs(ctx, place.Batch{Run: run, In: place.RepositoryA}); (err != nil) != (run == 2) {
						g.Errorf("the call of %d gave %v", run, err)
					}
				}
			})
			synctest.Wait()
		}
		all.Wait()
		var got []string
		for _, one := range g.since(begun) {
			got = append(got, strings.TrimSuffix(strings.TrimPrefix(one, "GET jobs-a/actions/runs/"), "/jobs"))
		}
		// The first one asked again before the second came.
		if want := []string{"0", "0", "1", "3", "4", "0", "1", "3", "4", "1", "3", "4"}; !slices.Equal(got, want) {
			g.Errorf("GitHub was asked for the runs %q; want %q", got, want)
		}
	})
}

// GitHub shuts out whoever goes on asking when it had too many requests.
func TestNothingIsAskedWhileGitHubWantsNothing(t *testing.T) {
	bubble(t, func(g *github) {
		p := g.place()
		for _, step := range []struct {
			name   string
			answer http.HandlerFunc
			wait   time.Duration // from this call to the next one
		}{
			{"it had too many", tooMany("90"), 90 * time.Second},
			{"it had too many again, and names less", tooMany("1"), 180 * time.Second},
			{"it had too many again, and names more", tooMany("600"), 600 * time.Second},
			{"it answers", nil, aTurn},
			{"it had too many later", tooMany("20"), 20 * time.Second},
			{"it answers again", nil, aTurn},
			{"it names less than a turn", tooMany("1"), aTurn},
			{"it is out of order", refuse(http.StatusBadGateway), aTurn},
		} {
			g.change(someJobs, step.answer)
			begun := time.Now()
			if err := g.look(p); (err != nil) != (step.answer != nil) || time.Since(begun) != 0 {
				g.Errorf("%s: after %v it gave %v", step.name, time.Since(begun), err)
			}
			// The next step begins when a call may go, and this one says when.
			ctx, end := context.WithTimeout(g.Context(), step.wait-1)
			if err := p.Cancel(ctx, place.Batch{In: place.RepositoryB}); !errors.Is(err, context.DeadlineExceeded) {
				g.Errorf("%s: a call went before %v, and gave %v", step.name, step.wait, err)
			}
			end()
			synctest.Sleep(1)
		}
	})
}

// One call is refused while another one waits for its turn, which was to come
// before the time that GitHub names.
func TestWhoWaitsHearsOfTheRefusal(t *testing.T) {
	bubble(t, func(g *github) {
		p, begun := g.place(), time.Now()
		g.change(someJobs, func(w http.ResponseWriter, r *http.Request) {
			g.change(someJobs, nil)
			tooMany("90")(w, r)
		})
		var all sync.WaitGroup
		refused := make(chan error, 2)
		for range 2 {
			all.Go(func() { refused <- g.look(p) })
		}
		all.Wait()
		if first, second := <-refused, <-refused; first == nil || second != nil {
			g.Errorf("the calls gave %v and %v; want a refusal and none", first, second)
		}
		if got, want := g.after(begun), []time.Duration{0, 90 * time.Second}; !slices.Equal(got, want) {
			g.Errorf("GitHub was asked after %v; want %v", got, want)
		}
	})
}

// The token of a call is asked for inside it, and GitHub counts that as well.
func TestARefusedTokenHoldsTheCallsToo(t *testing.T) {
	bubble(t, func(g *github) {
		p := g.place()
		synctest.Sleep(time.Hour)
		g.mux.HandleFunc(aToken, tooMany("90"))
		begun := time.Now()
		for range 2 {
			if err := g.look(p); err == nil {
				g.Error("a call with no token gave no error")
			}
		}
		// The App is asked first where it is installed.
		if got, want := slices.Compact(g.after(begun)), []time.Duration{0, 90 * time.Second}; !slices.Equal(got, want) {
			g.Errorf("GitHub was asked after %v; want %v", got, want)
		}
	})
}

// A call that waits leaves when its question ends.
func TestAWaitEndsWithItsQuestion(t *testing.T) {
	bubble(t, func(g *github) {
		p := g.place()
		if err := g.look(p); err != nil {
			g.Fatal(err)
		}
		moment := time.Now()
		ctx, end := context.WithTimeout(g.Context(), time.Second)
		defer end()
		err := p.Cancel(ctx, place.Batch{Run: 41, In: place.RepositoryA})
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(moment) != time.Second {
			g.Errorf("after %v it gave %v", time.Since(moment), err)
		}
		synctest.Wait()
		if asked := g.since(moment.Add(1)); len(asked) != 0 {
			g.Errorf("it asked %q", asked)
		}
	})
}

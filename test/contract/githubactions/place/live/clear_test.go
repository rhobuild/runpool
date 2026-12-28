// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package live_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/live"
)

// What removes each thing that fill makes, in the order in which it has to be
// asked.
const (
	endsTheRun       = "POST jobs-a/actions/runs/41/cancel"
	removesTheRunner = "DELETE /rest/_apis/distributedtask/pools/0/agents/1"
	removesTheSet    = "DELETE runnerscalesets/1"
	removesTheRest   = "DELETE runner-groups/2"
)

var removals = []string{endsTheRun, removesTheRunner, removesTheSet, removesTheRest}

// fill makes one thing of each kind for a question, whose time then ends.
func (g *github) fill() (*live.Place, place.Batch) {
	g.Helper()
	p := g.place()
	ctx, end := context.WithCancel(g.Context())
	defer end()
	group, err := p.Group(ctx, "some")
	if err != nil {
		g.Fatal(err)
	}
	set, err := p.Set(ctx, place.Organization, place.Set{Name: "some", Group: group.Number})
	if err != nil {
		g.Fatal(err)
	}
	if _, err := p.Runner(ctx, place.Organization, set.ID, "some-1"); err != nil {
		g.Fatal(err)
	}
	if there := g.sets(p, place.Organization, group.Number); !slices.Equal(there, []string{"some"}) {
		g.Fatalf("the group has the sets %q; want the one that was made in it", there)
	}
	batch, err := p.Queue(ctx, place.RepositoryA, place.Job{Name: "first"}, place.Job{Name: "second"})
	if err != nil {
		g.Fatal(err)
	}
	return p, batch
}

// clear gives a minute to remove what is there.
func (g *github) clear(p *live.Place) error {
	ctx, end := context.WithTimeout(g.Context(), time.Minute)
	defer end()
	return p.Clear(ctx)
}

// removed tells what was asked to remove, in its order.
func (g *github) removed() []string {
	return slices.DeleteFunc(g.since(time.Time{}), func(what string) bool { return !slices.Contains(removals, what) })
}

// What stays in the test organization is found by the next question, which
// takes it for its own.
func TestNothingIsLeft(t *testing.T) {
	bubble(t, func(g *github) {
		p, _ := g.fill()
		if err := g.clear(p); err != nil {
			g.Fatal(err)
		}
		if got := g.removed(); !slices.Equal(got, removals) {
			g.Errorf("it asked %q; want %q", got, removals)
		}
		if left := g.sets(p, place.Organization, 2); len(left) != 0 {
			g.Errorf("the sets %q are left", left)
		}
		// The next question clears what is its own.
		if err := g.clear(p); err != nil || len(g.removed()) != len(removals) {
			g.Errorf("the second time it gave %v, and asked %q in all", err, g.removed())
		}
	})
}

// A question cancels its own runs, and there may be more of them than the turns that
// Clear has.
func TestACancelledRunIsNotCancelledAgain(t *testing.T) {
	bubble(t, func(g *github) {
		p, batch := g.fill()
		if err := p.Cancel(g.Context(), batch); err != nil {
			g.Fatal(err)
		}
		if err := g.clear(p); err != nil {
			g.Fatal(err)
		}
		if got := g.removed(); !slices.Equal(got, removals) {
			g.Errorf("it asked %q; want %q", got, removals)
		}
	})
}

// GitHub refuses for a while to remove what has just been used.
func TestWhatIsRefusedIsAskedAgain(t *testing.T) {
	for name, test := range map[string]struct {
		refuses func(*github) (mend func())
		again   string
	}{
		"a run": {func(g *github) func() {
			g.change(aCancel, refuse(http.StatusInternalServerError))
			return func() { g.change(aCancel, nil) }
		}, endsTheRun},
		"a runner": {func(g *github) func() {
			return g.Break(simulator.RemoveRunner, simulator.Always(http.StatusNotImplemented))
		}, removesTheRunner},
		"a set": {func(g *github) func() {
			return g.Break(simulator.Delete, simulator.Always(http.StatusNotImplemented))
		}, removesTheSet},
		"a group": {func(g *github) func() {
			g.change("DELETE "+theGroups+"/{group}", refuse(http.StatusConflict))
			return func() { g.change("DELETE "+theGroups+"/{group}", nil) }
		}, removesTheRest},
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, func(g *github) {
				p, _ := g.fill()
				mend := test.refuses(g)
				if err := g.clear(p); err == nil || errors.Is(err, context.DeadlineExceeded) {
					g.Errorf("GitHub did not remove it, and it gave %v; want why", err)
				}
				times := map[string]int{}
				for _, one := range g.removed() {
					times[one]++
				}
				for _, one := range removals {
					if one == test.again && (times[one] < 5 || times[one] > 12) || one != test.again && times[one] != 1 {
						g.Errorf("in a minute it asked %s %d times", one, times[one])
					}
				}
				mend()
				if err := g.clear(p); err != nil {
					g.Errorf("once GitHub removes it, it gave %v", err)
				}
				if got := g.removed(); got[len(got)-1] != test.again {
					g.Errorf("at the end it asked %s; want %s", got[len(got)-1], test.again)
				}
			})
		})
	}
}

// Somebody else, or an answer that was lost, may have removed it before.
func TestWhatIsGoneIsRemoved(t *testing.T) {
	bubble(t, func(g *github) {
		p, _ := g.fill()
		client, err := p.Client(place.Organization)
		if err != nil {
			g.Fatal(err)
		}
		if err := errors.Join(client.RemoveRunner(g.Context(), 1), client.DeleteRunnerScaleSet(g.Context(), 1)); err != nil {
			g.Fatal(err)
		}
		g.change("DELETE "+theGroups+"/{group}", refuse(http.StatusNotFound))
		if err := g.clear(p); err != nil {
			g.Error(err)
		}
	})
}

// A run that has ended is not cancelled, and one is not over while a job of it
// is not, or was not made yet.
func TestARunThatEndedIsLeftAlone(t *testing.T) {
	const ended, runs, skipped = `{"name":"first","status":"completed","conclusion":"success"}`,
		`{"name":"second","status":"in_progress"}`, `{"name":"grouped","status":"completed","conclusion":"skipped"}`
	for name, test := range map[string]struct {
		jobs string
		want bool
	}{
		"both ended":      {`{"total_count":3,"jobs":[` + ended + "," + skipped + "," + ended + `]}`, false},
		"one runs":        {`{"total_count":3,"jobs":[` + ended + "," + runs + "," + ended + `]}`, true},
		"one is not made": {`{"total_count":2,"jobs":[` + ended + "," + skipped + `]}`, true},
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, func(g *github) {
				p, batch := g.fill()
				g.jobs = test.jobs
				if _, err := p.Jobs(g.Context(), batch); err != nil {
					g.Fatal(err)
				}
				if err := g.clear(p); err != nil {
					g.Fatal(err)
				}
				if got := g.removed(); slices.Contains(got, endsTheRun) != test.want {
					g.Errorf("it asked %q", got)
				}
			})
		})
	}
}

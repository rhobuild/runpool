// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package live_test

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

// dispatched reads what the workflow was given with the last run.
func (g *github) dispatched() map[string]string {
	g.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	var sent struct{ Inputs map[string]string }
	for _, one := range slices.Backward(g.asked) {
		if strings.HasSuffix(one.what, "/dispatches") {
			if err := json.Unmarshal([]byte(one.body), &sent); err != nil {
				g.Error(err)
			}
			break
		}
	}
	return sent.Inputs
}

// Whoever waits for the jobs of such a run would wait for nothing.
func TestARunWithoutItsJobsIsTold(t *testing.T) {
	const one = `{"total_count":1,"jobs":[{"name":"first","status":"queued","run_attempt":1}]}`
	for name, test := range map[string]struct{ jobs, run, says string }{
		"GitHub does not let it start": {`{"total_count":0,"jobs":[]}`, `{"status":"completed","conclusion":"startup_failure"}`, `as "startup_failure" with 0 of its 2 jobs`},
		"GitHub makes one alone":       {one, `{"status":"completed","conclusion":"failure"}`, `as "failure" with 1 of its 2 jobs`},
		"GitHub takes too long":        {one, `{"status":"queued"}`, "did not make the 2 jobs of a run in 2m0s"},
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, func(g *github) {
				p := g.place()
				g.jobs, g.run = test.jobs, test.run
				moment := time.Now()
				_, err := p.Queue(g.Context(), place.RepositoryA, place.Job{Name: "first"}, place.Job{Name: "second"})
				if err == nil || !strings.Contains(err.Error(), test.says) {
					g.Errorf("it gave %v; want one that says %q", err, test.says)
				}
				if took := time.Since(moment); took > 2*time.Minute+time.Second {
					g.Errorf("it took %s", took)
				}
				// It may go on, and nobody else ends it.
				if err := g.clear(p); err != nil || !slices.Equal(g.removed(), []string{endsTheRun}) {
					g.Errorf("to clear gave %v, and asked %q", err, g.removed())
				}
			})
		})
	}
}

// GitHub makes the jobs some seconds after it takes the run, and one of its answers may
// fail meanwhile.
func TestAQueueLastsUntilTheJobsAreMade(t *testing.T) {
	bubble(t, func(g *github) {
		p := g.place()
		moment := time.Now()
		g.change(someJobs, func(w http.ResponseWriter, _ *http.Request) {
			told := `{"total_count":0,"jobs":[]}`
			switch since := time.Since(moment); {
			case since < 5*time.Second:
				w.WriteHeader(http.StatusBadGateway)
				return
			case since >= 20*time.Second:
				told = `{"total_count":1,"jobs":[{"name":"first","status":"queued","run_attempt":1}]}`
			}
			if _, err := io.WriteString(w, told); err != nil {
				g.Error(err)
			}
		})
		if _, err := p.Queue(g.Context(), place.RepositoryA, place.Job{Name: "first"}); err != nil {
			g.Fatal(err)
		}
		if took := time.Since(moment); took < 20*time.Second || took > 30*time.Second {
			g.Errorf("it took %s; want what GitHub took and no more than its next answers", took)
		}
	})
}

// That the jobs did not come is not what happened when GitHub refused to tell of them.
func TestAQueueTellsWhatGitHubRefused(t *testing.T) {
	bubble(t, func(g *github) {
		p := g.place()
		g.change(someJobs, refuse(http.StatusForbidden))
		if _, err := p.Queue(g.Context(), place.RepositoryA, place.Job{Name: "first"}); err == nil || !strings.Contains(err.Error(), "403 Forbidden") {
			g.Errorf("it gave %v; want the refusal", err)
		}
	})
}

// A run may make its jobs and end between the two times that GitHub is asked.
func TestAQueueSeesTheJobsOfARunThatEnded(t *testing.T) {
	bubble(t, func(g *github) {
		p := g.place()
		g.jobs = `{"total_count":0,"jobs":[]}`
		g.change(aRun, func(w http.ResponseWriter, _ *http.Request) {
			g.jobs = `{"total_count":1,"jobs":[{"name":"first","status":"completed","conclusion":"success","run_attempt":1}]}`
			if _, err := io.WriteString(w, `{"status":"completed","conclusion":"success"}`); err != nil {
				g.Error(err)
			}
		})
		if _, err := p.Queue(g.Context(), place.RepositoryA, place.Job{Name: "first"}); err != nil {
			g.Error(err)
		}
	})
}

func TestEachJobIsQueuedAsItWasAsked(t *testing.T) {
	bubble(t, func(g *github) {
		p := g.place()
		batch, err := p.Queue(g.Context(), place.RepositoryB,
			place.Job{Name: "first", RunsOn: place.RunsOn{Labels: []string{"small", "arm64"}}, Lasts: 90 * time.Second},
			place.Job{Name: "second", RunsOn: place.RunsOn{Labels: []string{"small"}, Group: "some"}, Lasts: 1500 * time.Millisecond},
			place.Job{Name: "third", RunsOn: place.RunsOn{Labels: []string{"large"}}},
			place.Job{Name: "fourth", RunsOn: place.RunsOn{Labels: []string{"small"}}, Works: true},
			place.Job{Name: "fifth", RunsOn: place.RunsOn{Labels: []string{"small"}}, Works: true, Container: "an/image", Lasts: time.Second})
		if err != nil || batch != (place.Batch{Run: 41, In: place.RepositoryB}) {
			g.Errorf("it gave %+v, %v; want the run 41", batch, err)
		}
		sent := g.dispatched()
		for input, want := range map[string]string{
			"jobs":    `[{"name":"first","labels":["small","arm64"],"lasts":90},{"name":"third","labels":["large"],"lasts":0}]`,
			"grouped": `[{"name":"second","group":"some","labels":["small"],"lasts":1.5}]`,
			"whole": `[{"name":"fourth","labels":["small"],"lasts":0,"container":null},` +
				`{"name":"fifth","labels":["small"],"lasts":1,"container":{"image":"an/image"}}]`,
		} {
			if sent[input] != want {
				g.Errorf("%s was %s; want %s", input, sent[input], want)
			}
		}
		if _, err := p.Queue(g.Context(), place.RepositoryB); err != nil {
			g.Fatal(err)
		}
		if again := g.dispatched(); again["jobs"] != "[]" || again["grouped"] != "[]" || again["whole"] != "[]" || again["correlation_id"] == sent["correlation_id"] {
			g.Errorf("a run with no job was given %q, after %q", again, sent["correlation_id"])
		}
	})
}

// GitHub would take such a job and start another than the one that was asked.
func TestAJobThatTheWorkflowLacksIsNotQueued(t *testing.T) {
	bubble(t, func(g *github) {
		p := g.place()
		for name, job := range map[string]place.Job{
			"one that works in a group":     {Name: "a", RunsOn: place.RunsOn{Labels: []string{"small"}, Group: "some"}, Works: true},
			"one that waits in a container": {Name: "a", RunsOn: place.RunsOn{Labels: []string{"small"}}, Container: "an/image"},
		} {
			asked := len(g.asked)
			if batch, err := p.Queue(g.Context(), place.RepositoryA, job); err == nil || len(g.asked) != asked {
				g.Errorf("%s was queued as %+v", name, batch)
			}
		}
	})
}

// A run whose number never came goes on, and only a person can find it. A second
// one would be counted with it.
func TestARunThatMayGoOnIsTold(t *testing.T) {
	for name, test := range map[string]struct {
		answer http.HandlerFunc
		may    bool
	}{
		"GitHub never answers":     {func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, true},
		"GitHub is out of order":   {refuse(http.StatusBadGateway), true},
		"GitHub gives no number":   {refuse(http.StatusNoContent), true},
		"GitHub refuses":           {refuse(http.StatusUnprocessableEntity), false},
		"GitHub had too many asks": {refuse(http.StatusTooManyRequests), false},
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, func(g *github) {
				p := g.place()
				g.change(aDispatch, test.answer)
				moment := time.Now()
				_, err := p.Queue(g.Context(), place.RepositoryA, place.Job{Name: "first"})
				if err == nil {
					g.Fatal("a run that nobody knows gave no error")
				}
				if told := strings.Contains(err.Error(), g.dispatched()["correlation_id"]); told != test.may {
					g.Errorf("it says %q", err)
				}
				if asked := g.since(moment); len(asked) != 1 {
					g.Errorf("it asked %q; want one run", asked)
				}
			})
		})
	}
}

// GitHub gives a time of start to a job that waits, and one job more for the
// half of the workflow that was given none.
func TestARecordTellsWhatIsKnownOfAJob(t *testing.T) {
	bubble(t, func(g *github) {
		p := g.place()
		g.jobs = `{"total_count":4,"jobs":[
			{"name":"grouped","status":"completed","conclusion":"skipped","run_attempt":1,
			 "created_at":"2026-12-25T10:00:00Z","started_at":"2026-12-25T10:00:00Z","completed_at":"2026-12-25T10:00:00Z"},
			{"name":"waits","status":"queued","conclusion":null,"runner_name":null,"run_attempt":1,
			 "created_at":"2026-12-25T10:00:00Z","started_at":"2026-12-25T10:00:00Z","completed_at":null},
			{"name":"runs","status":"in_progress","conclusion":null,"runner_name":"r-1","run_attempt":1,
			 "created_at":"2026-12-25T10:00:00Z","started_at":"2026-12-25T10:00:07Z","completed_at":null},
			{"name":"ended","status":"completed","conclusion":"failure","runner_name":"r-2","run_attempt":2,
			 "created_at":"2026-12-25T10:00:00Z","started_at":"2026-12-25T10:00:08Z","completed_at":"2026-12-25T10:01:00Z"}]}`
		got, err := p.Jobs(g.Context(), place.Batch{Run: 41, In: place.RepositoryC})
		if err != nil {
			g.Fatal(err)
		}
		at := func(seconds int) time.Time { return time.Date(2026, 12, 25, 10, 0, seconds, 0, time.UTC) }
		want := []place.Record{
			{Name: "waits", State: "queued", Attempt: 1, Queued: at(0)},
			{Name: "runs", State: "in_progress", Runner: "r-1", Attempt: 1, Queued: at(0), Started: at(7)},
			{Name: "ended", State: "completed", Result: "failure", Runner: "r-2", Attempt: 2, Queued: at(0), Started: at(8), Ended: at(60)},
		}
		if !slices.Equal(got, want) {
			g.Errorf("it gave\n%+v; want\n%+v", got, want)
		}
		if last := g.last().what; last != "GET /repos/acme/jobs-c/actions/runs/41/jobs" {
			g.Errorf("it asked %s", last)
		}
	})
}

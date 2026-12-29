// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package live_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/live"
)

// key is of these tests alone, and is made anew each time that they run.
var key = sync.OnceValues(func() (*rsa.PrivateKey, error) { return rsa.GenerateKey(rand.Reader, 2048) })

// request is one call to GitHub.
type request struct {
	what string // its method and its path
	body string
	at   time.Time
}

// github is a GitHub with no network. The simulated one has the scale sets and
// the tokens, and what this one adds is the rest of the REST API.
type github struct {
	*testing.T
	*simulator.GitHub
	mux          *http.ServeMux
	repositories map[string]int64 // of acme, by name
	served       []int64          // the repositories of the group
	jobs         string           // what a run tells of its jobs, when it is not those that were asked
	run          string           // how a run stands

	mu      sync.Mutex
	asked   []request
	instead map[string]http.HandlerFunc // by the pattern of the route
}

const (
	aDispatch = "POST api.github.com/repos/acme/{repository}/actions/workflows/jobs.yml/dispatches"
	aRun      = "GET api.github.com/repos/acme/{repository}/actions/runs/{run}"
	aCancel   = "POST api.github.com/repos/acme/{repository}/actions/runs/{run}/cancel"
	someJobs  = "GET api.github.com/repos/acme/{repository}/actions/runs/{run}/jobs"
	anApp     = "GET api.github.com/app/installations"
	aWorkflow = "GET api.github.com/repos/acme/{repository}/contents/.github/workflows/jobs.yml"
	anAction  = "GET api.github.com/repos/acme/{repository}/contents/.github/actions/look/action.yml"
	theGroups = "api.github.com/orgs/acme/actions/runner-groups"
	aNewSet   = "POST broker.actions.githubusercontent.com/rest/_apis/runtime/runnerscalesets"
)

// bubble runs a test on a simulated clock.
func bubble(t *testing.T, body func(*github)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		g := &github{T: t, GitHub: simulator.New(simulator.Measured()), mux: http.NewServeMux(), instead: map[string]http.HandlerFunc{},
			repositories: map[string]int64{"jobs-a": 7, "jobs-b": 8, "jobs-c": 9}, run: `{"status":"queued"}`}
		g.mux.Handle("/", g.GitHub)
		g.answer(anApp, func(http.ResponseWriter, *http.Request) any {
			return []any{map[string]any{"id": 5, "account": map[string]any{"login": "acme", "id": 90210077, "node_id": "O_kgDOacme"}}}
		})
		g.answer("GET api.github.com/installation/repositories", func(http.ResponseWriter, *http.Request) any {
			var all []any
			for name, number := range g.repositories {
				all = append(all, map[string]any{"id": number, "node_id": "R_kgDO" + name, "full_name": "acme/" + name})
			}
			return map[string]any{"total_count": len(all), "repositories": all}
		})
		for route, file := range map[string]string{aWorkflow: "jobs.yml", anAction: "action.yml"} {
			text, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			g.answer(route, func(http.ResponseWriter, *http.Request) any {
				return map[string]any{"encoding": "base64", "content": text}
			})
		}
		run := 40
		g.answer(aDispatch, func(http.ResponseWriter, *http.Request) any {
			run++
			return map[string]any{"workflow_run_id": run}
		})
		g.answer(someJobs, func(http.ResponseWriter, *http.Request) any { return g.made() })
		g.answer(aRun, func(http.ResponseWriter, *http.Request) any { return json.RawMessage(g.run) })
		g.answer(aCancel, func(http.ResponseWriter, *http.Request) any { return nil })
		g.answer("POST "+theGroups, func(http.ResponseWriter, *http.Request) any {
			g.Group("acme", simulator.RunnerGroup{Name: "some"})
			return map[string]any{"id": 2}
		})
		g.answer("GET "+theGroups+"/{group}/repositories", func(http.ResponseWriter, *http.Request) any {
			all := []any{}
			for _, number := range g.served {
				all = append(all, map[string]any{"id": number})
			}
			return map[string]any{"total_count": len(all), "repositories": all}
		})
		g.answer("DELETE "+theGroups+"/{group}", func(http.ResponseWriter, *http.Request) any { return nil })
		body(g)
	})
}

// answer gives a route its answer, which a test may change.
func (g *github) answer(route string, with func(http.ResponseWriter, *http.Request) any) {
	g.mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		other := g.instead[route]
		g.mu.Unlock()
		if other != nil {
			other(w, r)
			return
		}
		if err := json.NewEncoder(w).Encode(with(w, r)); err != nil {
			g.Error(err)
		}
	})
}

// ServeHTTP writes down each request before it is answered.
func (g *github) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		g.Error(err)
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	g.mu.Lock()
	g.asked = append(g.asked, request{r.Method + " " + r.URL.Path, string(body), time.Now()})
	g.mu.Unlock()
	g.mux.ServeHTTP(w, r)
}

// change gives another answer to a route, until it is changed again.
func (g *github) change(route string, other http.HandlerFunc) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.instead[route] = other
}

// made tells the jobs of a run: those that the last one was asked for, which wait.
func (g *github) made() any {
	if g.jobs != "" {
		return json.RawMessage(g.jobs)
	}
	all := []any{}
	for name, input := range g.dispatched() {
		var asked []struct{ Name string }
		if name == "correlation_id" {
			continue
		}
		if err := json.Unmarshal([]byte(input), &asked); err != nil {
			g.Error(err)
		}
		for _, one := range asked {
			all = append(all, map[string]any{"name": one.Name, "status": "queued", "run_attempt": 1})
		}
	}
	return map[string]any{"total_count": len(all), "jobs": all}
}

// refuse is an answer with a status and nothing else.
func refuse(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }
}

// since gives what was asked from a moment on, and says each thing without what
// all of them have.
func (g *github) since(moment time.Time) []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var all []string
	for _, one := range g.asked {
		if !one.at.Before(moment) {
			all = append(all, strings.NewReplacer("/repos/acme/", "", "/orgs/acme/actions/", "", "/rest/_apis/runtime/", "").Replace(one.what))
		}
	}
	return all
}

// last is the last request that came.
func (g *github) last() request {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.asked[len(g.asked)-1]
}

func (g *github) open(ctx context.Context) (*live.Place, error) {
	g.Helper()
	private, err := key()
	if err != nil {
		g.Fatal(err)
	}
	g.Install(simulator.App{ClientID: "the-app", Installation: 5, Account: "acme", Key: &private.PublicKey})
	return live.New(ctx, live.Config{
		ID:        "the-app",
		App:       &scaleset.SignerJWTProvider{ClientID: "the-app", Signer: private},
		Every:     aTurn,
		Transport: httptest.NewTestServer(g, g).Client().Transport,
	})
}

// place opens the place, and lets the time go on until its next request can be
// made at once.
func (g *github) place() *live.Place {
	g.Helper()
	p, err := g.open(g.Context())
	if err != nil {
		g.Fatal(err)
	}
	synctest.Sleep(time.Minute)
	return p
}

// sets are the names of the scale sets of an address in a group.
func (g *github) sets(p *live.Place, at place.Address, group int) []string {
	g.Helper()
	client, err := p.Client(at)
	if err != nil {
		g.Fatal(err)
	}
	all, err := client.ListRunnerScaleSets(g.Context(), group)
	if err != nil {
		g.Fatal(err)
	}
	var names []string
	for _, one := range all {
		names = append(names, one.Name)
	}
	slices.Sort(names)
	return names
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package live_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

// A repository that is taken for another one gives an answer that is wrong and
// looks right.
func TestEachRepositoryIsKnownByItsLetter(t *testing.T) {
	for name, test := range map[string]struct {
		repositories map[string]int64
		a, b, c      string // empty when the place is refused
	}{
		"three":                    {map[string]int64{"jobs-a": 1, "jobs-b": 2, "jobs-c": 3}, "jobs-a", "jobs-b", "jobs-c"},
		"their names in no order":  {map[string]int64{"z-a": 3, "x-b": 2, "y-c": 1}, "z-a", "x-b", "y-c"},
		"one with its trial's end": {map[string]int64{"jobs-a": 1, "jobs-b": 2, "jobs-c-renamed": 3}, "jobs-a", "jobs-b", "jobs-c-renamed"},
		"two":                      {repositories: map[string]int64{"jobs-a": 1, "jobs-b": 2}},
		"a fourth":                 {repositories: map[string]int64{"jobs-a": 1, "jobs-b": 2, "jobs-c": 3, "docs": 4}},
		"two of one letter":        {repositories: map[string]int64{"jobs-a": 1, "old-a": 2, "jobs-c": 3}},
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, func(g *github) {
				g.repositories = test.repositories
				p, err := g.open(g.Context())
				if (err == nil) != (test.a != "") {
					g.Fatalf("the place gave %v", err)
				}
				if err != nil {
					return
				}
				synctest.Sleep(time.Second)
				moment := time.Now()
				for _, at := range []place.Address{place.RepositoryA, place.RepositoryB, place.RepositoryC} {
					if _, err := p.Queue(g.Context(), at); err != nil {
						g.Error(err)
					}
				}
				want := []string{}
				for i, one := range []string{test.a, test.b, test.c} {
					want = append(want, "POST "+one+"/actions/workflows/jobs.yml/dispatches", fmt.Sprintf("GET %s/actions/runs/%d/jobs", one, 41+i))
				}
				if got := g.since(moment); !slices.Equal(got, want) {
					g.Errorf("it asked %q; want %q", got, want)
				}
			})
		})
	}
}

// Another workflow would queue other jobs than those that the program counts, and with
// another action, or none, those that work would end otherwise.
func TestAnotherWorkflowIsRefused(t *testing.T) {
	for name, at := range map[string]place.Address{"jobs-a": place.RepositoryA, "jobs-b": place.RepositoryB, "jobs-c": place.RepositoryC} {
		for route, file := range map[string]string{aWorkflow: "jobs.yml", anAction: "action.yml"} {
			t.Run(name+"/"+file, func(t *testing.T) {
				bubble(t, func(g *github) {
					g.answer(strings.Replace(route, "{repository}", name, 1), func(http.ResponseWriter, *http.Request) any {
						return map[string]any{"encoding": "base64", "content": []byte("name: Jobs\n")}
					})
					_, err := g.open(g.Context())
					if err == nil {
						g.Fatal("a file of two words is taken for the one of this package")
					}
					told := err.Error()
					if !strings.Contains(told, string(at)) || !strings.Contains(told, file) || strings.Contains(told, "acme") || strings.Contains(told, name) {
						g.Errorf("it says %q; want which repository and file, and no name", told)
					}
				})
			})
		}
	}
}

// A runner that updates itself does it before it takes a job, and every time
// that is measured has that in it.
func TestASetForbidsTheUpdate(t *testing.T) {
	bubble(t, func(g *github) {
		p := g.place()
		for _, at := range []place.Address{place.Organization, place.RepositoryA} {
			made, err := p.Set(g.Context(), at, place.Set{Name: "some", Labels: []string{"small", "arm64"}})
			if err != nil {
				g.Fatal(err)
			}
			client, err := p.Client(at)
			if err != nil {
				g.Fatal(err)
			}
			is, err := client.GetRunnerScaleSetByID(g.Context(), made.ID)
			if err != nil {
				g.Fatal(err)
			}
			var labels []string
			for _, one := range is.Labels {
				labels = append(labels, one.Name)
			}
			if !is.RunnerSetting.DisableUpdate || is.Name != "some" || !slices.Equal(labels, []string{"small", "arm64"}) {
				g.Errorf("the set of the %s is %+v", at, is)
			}
		}
	})
}

// GitHub takes a set and may leave the setting out. The set is no use then, and
// is removed all the same.
func TestASetThatPermitsTheUpdateIsRefused(t *testing.T) {
	bubble(t, func(g *github) {
		p := g.place()
		g.mux.HandleFunc(aNewSet, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.NoBody
			if _, err := w.Write([]byte(`{"id":9,"name":"some","runnerSetting":{"disableUpdate":false}}`)); err != nil {
				g.Error(err)
			}
		})
		if set, err := p.Set(g.Context(), place.Organization, place.Set{Name: "some"}); err == nil {
			g.Errorf("it gave %+v", set)
		}
		removed := 0
		g.mux.HandleFunc(strings.Replace(aNewSet, "POST", "DELETE", 1)+"/9", func(w http.ResponseWriter, _ *http.Request) {
			removed++
			w.WriteHeader(http.StatusNoContent)
		})
		if err := g.clear(p); err != nil || removed != 1 {
			g.Errorf("it was removed %d times: %v", removed, err)
		}
	})
}

func TestAGroupTellsWhatItServes(t *testing.T) {
	for name, test := range map[string]struct {
		served []int64
		want   []place.Address
	}{
		"what it was given":              {[]int64{9, 7}, []place.Address{place.RepositoryA, place.RepositoryC}},
		"less than it was given":         {[]int64{7}, []place.Address{place.RepositoryA}},
		"a repository that nobody knows": {[]int64{7, 9, 11}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, func(g *github) {
				p, moment := g.place(), time.Now()
				g.served = test.served
				got, err := p.Group(g.Context(), "some", place.RepositoryA, place.RepositoryC)
				if (err == nil) != (test.want != nil) || !slices.Equal(got.Repositories, test.want) {
					g.Errorf("it gave %+v, %v; want %q", got, err, test.want)
				}
				if test.want != nil && (got.Name != "some" || got.Number != 2) {
					g.Errorf("it gave %+v; want the group 2", got)
				}
				begun := slices.IndexFunc(g.asked, func(one request) bool { return !one.at.Before(moment) })
				if body, want := g.asked[begun].body, `{"name":"some","selected_repository_ids":[7,9],"visibility":"selected"}`; body != want {
					g.Errorf("it asked for %s; want %s", body, want)
				}
			})
		})
	}
}

// GitHub answers 404 for a runner that is gone, and for each one that the App
// may not read.
func TestARunnerIsGoneWhereOneWasRead(t *testing.T) {
	says := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			if _, err := w.Write([]byte(body)); err != nil {
				t.Error(err)
			}
		}
	}
	bubble(t, func(g *github) {
		p := g.place()
		var answer http.HandlerFunc
		for _, of := range []string{"orgs/acme", "repos/acme/jobs-b"} {
			g.mux.HandleFunc("GET api.github.com/"+of+"/actions/runners/3", func(w http.ResponseWriter, r *http.Request) { answer(w, r) })
		}
		for _, step := range []struct {
			name   string
			at     place.Address
			answer http.HandlerFunc
			want   place.Listing
			fails  bool
		}{
			{"none was read", place.Organization, refuse(http.StatusNotFound), place.Listing{}, true},
			{"it has a job", place.Organization, says(`{"status":"online","busy":true}`), place.Listing{Online: true, Busy: true}, false},
			{"it is off", place.Organization, says(`{"status":"offline","busy":false}`), place.Listing{}, false},
			{"nobody knows how it is", place.Organization, says(`{"status":"asleep","busy":false}`), place.Listing{}, true},
			{"it is not there", place.Organization, refuse(http.StatusNotFound), place.Listing{Gone: true}, false},
			{"it may not be read", place.Organization, refuse(http.StatusForbidden), place.Listing{}, true},
			{"none was read in this repository", place.RepositoryB, refuse(http.StatusNotFound), place.Listing{}, true},
			{"it waits for a job", place.RepositoryB, says(`{"status":"online","busy":false}`), place.Listing{Online: true}, false},
			{"it is not in this repository", place.RepositoryB, refuse(http.StatusNotFound), place.Listing{Gone: true}, false},
		} {
			answer = step.answer
			got, err := p.Listed(g.Context(), step.at, 3)
			if got != step.want || (err != nil) != step.fails {
				g.Errorf("%s: it gave %+v, %v; want %+v", step.name, got, err, step.want)
			}
		}
	})
}

// Each client is as one of another machine, which has to begin by itself.
func TestEachClientIsNew(t *testing.T) {
	bubble(t, func(g *github) {
		p := g.place()
		first, err := p.Client(place.RepositoryA)
		if err != nil {
			g.Fatal(err)
		}
		if second, err := p.Client(place.RepositoryA); err != nil || first == second {
			g.Errorf("the second client is the first one: %v", err)
		}
	})
}

// What is said in a public log may come from GitHub, with an address in it. What each test is
// called there has to be the same when it begins and when it ends, or it seems not to end.
func TestAPublicTextLeadsNowhere(t *testing.T) {
	bubble(t, func(g *github) {
		g.repositories = map[string]int64{"runner-a": 90210081, "runner-b": 90210082, "runner-c-renamed": 90210083}
		p := g.place()
		for said, want := range map[string]string{
			"POST https://github.com/acme/runner-b/actions: refused":       "POST https://github.com/(repository b)/actions: refused",
			"the job of runner-a, at acme":                                 "the job of (repository a), at (organization)",
			"Acme/Runner-A, ACME%2Frunner-b and acme-labs":                 "(repository a), (organization)%2F(repository b) and (organization)-labs",
			"runner-c was acme/runner-c, and is acme/runner-c-renamed now": "(repository c) was (repository c), and is (repository c) now",
			`Get "https://a.test/acme/queue?session=1&sig=2": reset`:       `Get "https://a.test/(organization)/queue": reset`,
			"GET /user/90210077, /repositories/90210082: 404":              "GET /user/(organization), /repositories/(repository b): 404",
			"the nodes O_kgDOacme and R_kgDOrunner-a":                      "the nodes (organization) and (repository a)",
			"the-app at the installation 5, for 50 s":                      "(app) at the installation (installation), for 50 s",
			"run 1902100771 of the set 7":                                  "run 1902100771 of the set 7",
			"an error of testing, with its marks: \x0facme/run\x0e":        "an error of testing, with its marks: \x0f(part of a name)\x0e",
			"the words end in Acme/ru\nand in runner-":                     "the words end in (part of a name)\nand in (part of a name)",
			`it gave acme/run; {"error":"of acme/runne"}, %2Frunner-`:      `it gave (part of a name); {"error":"of (part of a name)"}, %2F(part of a name)`,
			"organization 9021007, n9021008 and node O_kgDOacm":            "organization (part of a name), n(part of a name) and node (part of a name)",
			"a runner of the runners, and one more runner.":                "a (part of a name) of the runners, and one more (part of a name).",
			"=== RUN   TestTheRunner":                                      "=== RUN   TestTheRunner",
			"=== RUN   TestTheRunner/runner":                               "=== RUN   TestTheRunner/(part of a name)",
			"--- PASS: TestTheRunner/runner (0.01s)":                       "--- PASS: TestTheRunner/(part of a name) (0.01s)",
			"/home/runner/work/a_test.go:7: runner_1 and runner-1":         "/home/runner/work/a_test.go:7: runner_1 and runner-1",
		} {
			if got := p.Public(said); got != want {
				g.Errorf("%q became %q; want %q", said, got, want)
			}
		}
		if url, installation := p.Target(place.RepositoryB); url != "https://github.com/acme/runner-b" || installation != 5 {
			g.Errorf("it has %s and the installation %d", url, installation)
		}
	})
}

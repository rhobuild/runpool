// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package live_test

import (
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/live"
)

// A runner that nobody starts is given as GitHub lists it, and is removed though GitHub does
// not say how it does.
func TestARunnerIsAsGitHubListsIt(t *testing.T) {
	const list = "GET broker.actions.githubusercontent.com/rest/_apis/distributedtask/pools/0/agents"
	says := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			if _, err := w.Write([]byte(body)); err != nil {
				t.Error(err)
			}
		}
	}
	for name, test := range map[string]struct {
		list http.HandlerFunc // the one of the simulated GitHub when there is none
		want string           // empty when it lists none
		none bool             // it says nothing
	}{
		"by its name":      {nil, "some-1", false},
		"by another name":  {says(`{"count":1,"value":[{"id":1,"name":"some"}]}`), "some", false},
		"not at all":       {says(`{"count":0,"value":[]}`), "", false},
		"it does not tell": {refuse(http.StatusNotImplemented), "", true},
	} {
		t.Run(name, func(t *testing.T) {
			bubble(t, func(g *github) {
				p := g.place()
				set, err := p.Set(g.Context(), place.RepositoryA, place.Set{Name: "some"})
				if err != nil {
					g.Fatal(err)
				}
				if test.list != nil {
					g.mux.HandleFunc(list, test.list)
				}
				got, err := p.Runner(g.Context(), place.RepositoryA, set.ID, "some-1")
				if (err != nil) != test.none || (got != nil) != (test.want != "") || got != nil && got.Name != test.want {
					g.Errorf("it gave %+v, %v; want the runner %q", got, err, test.want)
				}
				if err := g.clear(p); err != nil || !slices.Contains(g.removed(), removesTheRunner) {
					g.Errorf("it removed %q, and gave %v; want the runner removed", g.removed(), err)
				}
			})
		})
	}
}

// Whoever asks which sets may be given a job has to hear of every one, also of those that
// another program made.
func TestTheSetsOfAnAddressAreAllThere(t *testing.T) {
	bubble(t, func(g *github) {
		p, another := g.place(), g.place()
		group, err := p.Group(g.Context(), "some")
		if err != nil {
			g.Fatal(err)
		}
		for _, one := range []struct {
			by    *live.Place
			at    place.Address
			name  string
			group int
		}{
			{p, place.Organization, "one", 0}, {another, place.Organization, "two", 0}, {another, place.Organization, "three", group.Number},
			{another, place.RepositoryA, "four", 0}, {p, place.RepositoryB, "five", 0},
		} {
			if _, err := one.by.Set(g.Context(), one.at, place.Set{Name: one.name, Group: one.group}); err != nil {
				g.Fatal(err)
			}
		}
		for at, want := range map[place.Address][]string{
			place.Organization: {"one", "three", "two"}, place.RepositoryA: {"four"}, place.RepositoryB: {"five"}, place.RepositoryC: nil,
		} {
			all, err := p.Sets(g.Context(), at)
			var got []string
			for _, one := range all {
				got = append(got, one.Name)
			}
			slices.Sort(got)
			if err != nil || !slices.Equal(got, want) {
				g.Errorf("the %s has the sets %q, and it gave %v; want %q", at, got, err, want)
			}
		}
	})
}

// Only what GitHub says of the thing itself is a refusal of its form.
func TestOnlyARefusedFormIsTold(t *testing.T) {
	for status, form := range map[int]bool{
		http.StatusBadRequest: true, http.StatusUnprocessableEntity: true,
		http.StatusForbidden: false, http.StatusNotFound: false, http.StatusConflict: false, http.StatusNotImplemented: false,
	} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			bubble(t, func(g *github) {
				p := g.place()
				set, err := p.Set(g.Context(), place.RepositoryA, place.Set{Name: "some"})
				if err != nil {
					g.Fatal(err)
				}
				g.mux.HandleFunc(aNewSet, refuse(status))
				g.mux.HandleFunc(aNewSet+"/{set}/generatejitconfig", refuse(status))
				_, ofSet := p.Set(g.Context(), place.RepositoryA, place.Set{Name: "another"})
				_, ofRunner := p.Runner(g.Context(), place.RepositoryA, set.ID, "some-1")
				for of, err := range map[string]error{"set": ofSet, "runner": ofRunner} {
					if err == nil || errors.Is(err, place.ErrRefused) != form {
						g.Errorf("of a %s it gave %v; want a refused form: %t", of, err, form)
					}
				}
			})
		})
	}
	t.Run("there is one of that name", func(t *testing.T) {
		bubble(t, func(g *github) {
			p := g.place()
			set, err := p.Set(g.Context(), place.RepositoryA, place.Set{Name: "some"})
			if err != nil {
				g.Fatal(err)
			}
			if _, err := p.Runner(g.Context(), place.RepositoryA, set.ID, "some-1"); err != nil {
				g.Fatal(err)
			}
			_, ofSet := p.Set(g.Context(), place.RepositoryA, place.Set{Name: "some"})
			_, ofRunner := p.Runner(g.Context(), place.RepositoryA, set.ID, "some-1")
			for of, err := range map[string]error{"set": ofSet, "runner": ofRunner} {
				if err == nil || errors.Is(err, place.ErrRefused) {
					g.Errorf("of a %s it gave %v; want that there is one", of, err)
				}
			}
		})
	})
}

// Each client that begins costs requests of the App, and a question makes a hundred sets.
func TestOneClientMakesTheSetsOfAnAddress(t *testing.T) {
	bubble(t, func(g *github) {
		p := g.place()
		makes := func(at place.Address, name string) (begins int) {
			before := len(g.Calls())
			if _, err := p.Set(g.Context(), at, place.Set{Name: name}); err != nil {
				g.Fatal(err)
			}
			for _, call := range g.Calls()[before:] {
				if call.Route == simulator.Exchange {
					begins++
				}
			}
			return begins
		}
		for _, at := range []place.Address{place.Organization, place.RepositoryA} {
			if first, second := makes(at, "one"), makes(at, "two"); first == 0 || second != 0 {
				g.Errorf("a client began with %d requests for the first set of the %s, and with %d for the second", first, at, second)
			}
		}
	})
}

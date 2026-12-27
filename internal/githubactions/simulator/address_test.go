// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator_test

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
)

// read asks the REST API for one thing.
func (w *world) read(path string) (int, map[string]any) {
	w.Helper()
	return w.ask("Bearer "+simulator.Token, http.MethodGet, api+path, nil)
}

// listed gives the things of an answer that has a list, each by its name.
func listed(answer map[string]any, list string) map[string]map[string]any {
	named := map[string]map[string]any{}
	all, _ := answer[list].([]any)
	for _, one := range all {
		thing, _ := one.(map[string]any)
		name := text(thing["name"])
		if name == "" {
			name = text(thing["full_name"])
		}
		named[name] = thing
	}
	return named
}

func TestAnAddressHasItsNumber(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		w.Publish("acme/open", true)
		w.Publish("acme/closed", true)
		w.Publish("acme/closed", false)
		numbers := map[any]bool{}
		for path, want := range map[string]struct {
			address string
			private any // an organization does not say
		}{
			"/repos/Acme/App":    {repository, true},
			"/repos/acme/open":   {"acme/open", false},
			"/repos/acme/closed": {"acme/closed", true},
			"/orgs/acme":         {owner, nil},
		} {
			status, body := w.read(path)
			if status != http.StatusOK || body["id"] != float64(w.Number(want.address)) || body["private"] != want.private {
				t.Errorf("%s: %d %v; want the number %d, and private = %v", path, status, body, w.Number(want.address), want.private)
			}
			numbers[body["id"]] = true
		}
		if len(numbers) != 4 {
			t.Errorf("the numbers of four addresses are %v; want no two the same", numbers)
		}
	})
}

// All that an address has goes with it to its new name, and what was given for it before
// serves on. The former name of a repository leads to it, and that of an organization to nothing,
// also for its repositories.
func TestARenameKeepsTheNumber(t *testing.T) {
	key := rsaKey(t)
	bubble(t, nil, func(t *testing.T, w *world) {
		w.Install(simulator.App{ClientID: "Iv1.app", Installation: 42, Account: owner, Key: &key.PublicKey})
		w.Group(owner, simulator.RunnerGroup{Name: "Second", Repositories: []string{"acme/app"}})
		number := w.Number(repository)
		l := w.listen(repository, "linux")
		run := w.Queue(job("linux"))
		w.Rename(repository, "acme/New")
		asked, err := http.NewRequestWithContext(w.Context(), http.MethodGet, api+"/repos/acme/app/actions/runners?page=1", nil)
		if err != nil {
			t.Fatal(err)
		}
		asked.Header.Set("Authorization", "Bearer "+simulator.Token)
		answer, err := w.via.RoundTrip(asked)
		if err != nil {
			t.Fatal(err)
		}
		defer answer.Body.Close()
		if want := fmt.Sprintf("%s/repositories/%d/actions/runners?page=1", api, number); answer.StatusCode != http.StatusMovedPermanently || answer.Header.Get("Location") != want {
			t.Errorf("by the former name: %d to %q; want 301 to %q", answer.StatusCode, answer.Header.Get("Location"), want)
		}
		if set, found, err := w.client(repository).ScaleSetByName(w.Context(), "", "linux"); err != nil || !found {
			t.Errorf("the set by the former name of its repository: %+v, %t, %v; want it found", set, found, err)
		}
		w.Rename(owner, "beta")
		if now := w.Number(repository); now != number {
			t.Errorf("the number of the former name = %d; want %d", now, number)
		}
		if m := l.poll(1); m == nil || w.Job(run).Set != "linux" {
			t.Errorf("message = %+v, job = %+v; want the job at the set that was there before", m, w.Job(run))
		}
		l.runner("runner-1")
		renamed := w.clientWith("beta/new", credential.Secret{App: &credential.AppKey{ClientID: "Iv1.app", InstallationID: 42, PrivateKey: written(key)}})
		if id, found, err := renamed.RunnerNamed(w.Context(), "runner-1"); err != nil || !found {
			t.Errorf("the runner by the new address, for the App that was installed: %d, %t, %v; want it found", id, found, err)
		}
		if set, err := renamed.MakeSet(w.Context(), 1, "other", []string{"other"}); err != nil || set.ID == l.set {
			t.Errorf("a set that is made now: %+v, %v; want it with a number of its own", set, err)
		}
		if _, body := w.read("/orgs/beta/actions/runner-groups/2/repositories"); listed(body, "repositories")["beta/new"]["id"] != float64(number) {
			t.Errorf("the group admits %v; want the repository by its new name", body)
		}
		if status, body := w.read("/repos/beta/new"); status != http.StatusOK || body["id"] != float64(number) {
			t.Errorf("by the new name: %d %v; want the number %d", status, body, number)
		}
		if _, body := w.read(fmt.Sprintf("/repositories/%d/actions/runners", number)); len(listed(body, "runners")) != 1 {
			t.Errorf("the runners by the number are %v; want the one", body)
		}
		for _, path := range []string{"/orgs/acme", "/repos/acme/app", "/repos/acme/new", "/repositories/99999"} {
			if status, _ := w.read(path); status != http.StatusNotFound {
				t.Errorf("%s: %d; want 404", path, status)
			}
		}
	})
}

func TestAnAddressIsReadByWhomItLetsIn(t *testing.T) {
	key := rsaKey(t)
	bubble(t, nil, func(t *testing.T, w *world) {
		w.Install(simulator.App{ClientID: "Iv1.app", Installation: 42, Account: owner, Key: &key.PublicKey})
		_, given := w.ask("Bearer "+signed(t, key, -time.Minute, 8*time.Minute), http.MethodPost, api+"/app/installations/42/access_tokens", nil)
		for _, tc := range []struct {
			token, path string
			want        int
		}{
			{text(given["token"]), "/repos/acme/app", http.StatusOK},
			{text(given["token"]), "/orgs/acme/actions/runner-groups", http.StatusOK},
			{text(given["token"]), "/repos/other/app", http.StatusForbidden},
			{text(given["token"]), "/enterprises/acme/actions/runners", http.StatusForbidden},
			{"another", "/repos/acme/app", http.StatusUnauthorized},
		} {
			if status, _ := w.ask("Bearer "+tc.token, http.MethodGet, api+tc.path, nil); status != tc.want {
				t.Errorf("%s: %d; want %d", tc.path, status, tc.want)
			}
		}
	})
}

func TestAGroupTellsWhomItAdmits(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		w.Group(owner, simulator.RunnerGroup{Name: "Second", Repositories: []string{"acme/App", "acme/tool"}, Public: true})
		for _, path := range []string{"/orgs/acme", "/enterprises/acme"} {
			_, body := w.read(path + "/actions/runner-groups")
			first := map[string]any{"id": 1.0, "name": "Default", "default": true, "visibility": "all", "allows_public_repositories": false}
			if got := listed(body, "runner_groups")["Default"]; !maps.Equal(got, first) {
				t.Errorf("%s: the default group is %v; want %v", path, got, first)
			}
		}
		_, body := w.read("/orgs/acme/actions/runner-groups")
		second := map[string]any{"id": 2.0, "name": "Second", "default": false, "visibility": "selected", "allows_public_repositories": true}
		if got := listed(body, "runner_groups")["Second"]; !maps.Equal(got, second) {
			t.Errorf("the second group is %v; want %v", got, second)
		}
		for group, want := range map[string][]string{"1": nil, "2": {"acme/app", "acme/tool"}} {
			_, body := w.read("/orgs/acme/actions/runner-groups/" + group + "/repositories")
			if got := slices.Sorted(maps.Keys(listed(body, "repositories"))); !slices.Equal(got, want) {
				t.Errorf("the group %s admits %v; want %v", group, got, want)
			}
		}
		if status, _ := w.read("/orgs/acme/actions/runner-groups/3/repositories"); status != http.StatusNotFound {
			t.Errorf("a group that does not exist: %d; want 404", status)
		}
	})
}

// A runner is online from when it can take a job until its program ends, whatever ends it.
func TestARunnerIsOnlineWhileItServes(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		l := w.listen(repository, "linux")
		w.Queue(job("linux"))
		l.poll(1)
		l.runner("busy")
		w.pass(time.Minute)
		l.runner("idle")
		l.runner("silent").Stop()
		w.pass(time.Minute)
		l.runner("connecting")
		_, body := w.read("/repos/acme/app/actions/runners")
		got := listed(body, "runners")
		for name, want := range map[string]struct {
			status string
			busy   bool
		}{"busy": {"online", true}, "idle": {"online", false}, "silent": {"offline", false}, "connecting": {"offline", false}} {
			if r := got[name]; r["status"] != want.status || r["busy"] != want.busy {
				t.Errorf("%s: %v; want %+v", name, r, want)
			}
		}
		if id, _, err := w.client(repository).RunnerNamed(w.Context(), "idle"); err != nil || got["idle"]["id"] == float64(id) {
			t.Errorf("the Actions service gives a runner the number %d, %v, and this list %v; want another", id, err, got["idle"]["id"])
		}
		if _, body := w.read("/orgs/acme/actions/runners"); body["total_count"] != 0.0 {
			t.Errorf("the runners of the organization are %v; want none of those of its repository", body)
		}
	})
}

func TestAListComesInPages(t *testing.T) {
	bubble(t, nil, func(t *testing.T, w *world) {
		var many []string
		for n := range 130 {
			many = append(many, fmt.Sprintf("acme/app-%d", n))
		}
		w.Group(owner, simulator.RunnerGroup{Name: "Second", Repositories: many})
		for query, want := range map[string]int{"": 30, "?per_page=100": 100, "?per_page=500": 100, "?per_page=100&page=2": 30, "?per_page=100&page=3": 0} {
			_, body := w.read("/orgs/acme/actions/runner-groups/2/repositories" + query)
			if got := len(listed(body, "repositories")); got != want || body["total_count"] != 130.0 {
				t.Errorf("%q brings %d of %v; want %d of 130", query, got, body["total_count"], want)
			}
		}
	})
}

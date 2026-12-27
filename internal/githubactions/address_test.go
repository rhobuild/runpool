// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// first keeps where the first request goes, and finds nothing there. An App gets its token
// before that one.
type first struct {
	given
	at string
}

func (f *first) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.HasSuffix(req.URL.Path, "/access_tokens") {
		return &http.Response{StatusCode: http.StatusCreated, Header: http.Header{}, Request: req,
			Body: io.NopCloser(strings.NewReader(`{"token":"t0ken"}`))}, nil
	}
	if f.at == "" {
		f.at = req.URL.String()
	}
	return f.given.RoundTrip(req)
}

// TestTheClientOfGitHubReadsAnAddressAsWeDo: it reads the address again by
// itself, for the scope and for the place of the API. Its first request is for
// a token to register runners with, and shows both. A call of ours goes to the same place.
func TestTheClientOfGitHubReadsAnAddressAsWeDo(t *testing.T) {
	calls := map[address.Scope]func(address.Address) string{
		address.Repository:   func(a address.Address) string { return "/repos/" + a.Owner + "/" + a.Repository },
		address.Organization: func(a address.Address) string { return "/orgs/" + a.Owner },
		address.Enterprise:   func(a address.Address) string { return "/enterprises/" + a.Owner },
	}
	app := installed(t)
	for _, raw := range []string{
		"https://github.com/acme/app.git",
		"https://github.com/orgs/acme",
		"https://github.com/Enterprises/acme",
		"https://GitHub.localhost/acme",
		"https://eu.GHE.com/acme/app",
		"https://ghe.com/acme",
		"https://ghe.example.com/enterprises/acme",
		"https://github.com.example.org/acme/app",
	} {
		a, err := address.Parse(raw)
		if err != nil {
			t.Fatalf("Parse(%q): %v", raw, err)
		}
		api := "https://" + a.Host + "/api/v3"
		if address.GitHubRuns(a.Host) {
			api = "https://api." + a.Host
		}
		for _, used := range []credential.Secret{{Token: secret.Hide("t0ken")}, app} {
			transport := &first{}
			client, err := NewClient(ClientConfig{ConfigURL: raw, Credential: used, Transport: transport})
			if err != nil {
				t.Fatalf("a client for %q: %v", raw, err)
			}
			if err := client.RemoveRunner(t.Context(), 5); err == nil {
				t.Errorf("%q: a call that found nothing is no error", raw)
			}
			if want := api + calls[a.Scope](a) + "/actions/runners/registration-token"; transport.at != want {
				t.Errorf("%q is read as %+v, and the client asks %q; want %q", raw, a, transport.at, want)
			}
			transport.at = ""
			if _, err := client.RunnersOf(t.Context(), 7); !errors.Is(err, ErrNotFound) {
				t.Errorf("%q: %v; want “%v”", raw, err, ErrNotFound)
			}
			if want := api + calls[a.Scope](a) + "/actions/runners?per_page=100&page=1"; transport.at != want {
				t.Errorf("%q is read as %+v, and we ask %q; want %q", raw, a, transport.at, want)
			}
		}
	}
}

// at makes a client of another address of the simulated GitHub.
func at(t *testing.T, github *simulator.GitHub, name string) *Client {
	t.Helper()
	client, err := NewClient(ClientConfig{ConfigURL: "https://github.com/" + name,
		Credential: credential.Secret{Token: secret.Hide(simulator.Token)}, Transport: github.Transport(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client
}

// TestANumberOutlivesARename, so that what is kept by it is found again. A client that has the
// former name of a repository reads the same one, and that of an organization finds nothing.
func TestANumberOutlivesARename(t *testing.T) {
	simulated(t, asMeasured, func(t *testing.T, github *simulator.GitHub, organization *Client) {
		repository := at(t, github, "acme/app")
		number := func(c *Client) string {
			got, err := c.Address(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			return got.Number
		}
		first, whole := number(repository), number(organization)
		if first != strconv.FormatInt(github.Number("acme/app"), 10) || whole != strconv.FormatInt(github.Number("acme"), 10) || first == whole {
			t.Fatalf("the numbers are %s and %s; want those of GitHub", first, whole)
		}
		github.Rename("acme/app", "acme/tool")
		if by, former := number(at(t, github, "acme/tool")), number(repository); by != first || former != first {
			t.Errorf("the renamed repository has the number %s, and %s by its former name; want %s", by, former, first)
		}
		github.Rename("acme", "beta")
		if by := number(at(t, github, "beta")); by != whole {
			t.Errorf("the renamed organization has the number %s; want %s", by, whole)
		}
		if _, err := organization.Address(t.Context()); !errors.Is(err, ErrNotFound) {
			t.Errorf("by its former name: %v; want “%v”", err, ErrNotFound)
		}
	})
}

// TestOnlyARepositoryIsPublic, and one that does not say whether it is private is not taken for
// either.
func TestOnlyARepositoryIsPublic(t *testing.T) {
	simulated(t, asMeasured, func(t *testing.T, github *simulator.GitHub, organization *Client) {
		github.Publish("acme/open", true)
		for name, tc := range map[string]struct {
			client *Client
			public bool
		}{
			"a public repository":  {at(t, github, "acme/open"), true},
			"a private repository": {at(t, github, "acme/app"), false},
			"an organization":      {organization, false},
		} {
			if got, err := tc.client.Address(t.Context()); err != nil || got.Public != tc.public {
				t.Errorf("%s: %+v, %v; want it public: %t", name, got, err, tc.public)
			}
		}
	})
}

// TestAnEnterpriseHasNoNumber, which is no error, and GitHub is not asked for it. Its groups
// are open to organizations, and nobody may take that for a list of repositories.
func TestAnEnterpriseHasNoNumber(t *testing.T) {
	simulated(t, asMeasured, func(t *testing.T, github *simulator.GitHub, _ *Client) {
		github.Group("enterprises/acme", simulator.RunnerGroup{Name: "Second", Repositories: []string{"acme/app"}, Public: true})
		c := at(t, github, "enterprises/acme")
		if got, err := c.Address(t.Context()); err != nil || got != (Address{}) || len(github.Calls()) != 0 {
			t.Errorf("%+v, %v, after %v; want no number, no error, and nothing asked", got, err, github.Calls())
		}
		want := []Group{{ID: 1, Name: "Default", Default: true}, {ID: 2, Name: "Second", Public: true}}
		if got, err := c.Groups(t.Context()); err != nil || !slices.Equal(got, want) {
			t.Errorf("%+v, %v; want %+v", got, err, want)
		}
		if got, err := c.Admitted(t.Context(), 2); got != nil || !errors.Is(asOurs(t, err), ErrFailed) {
			t.Errorf("%v, %v; want an error, and no list", got, err)
		}
	})
}

// TestAGroupSaysWhomItIsOpenTo. That of a repository is open to it alone.
func TestAGroupSaysWhomItIsOpenTo(t *testing.T) {
	simulated(t, asMeasured, func(t *testing.T, github *simulator.GitHub, organization *Client) {
		github.Group("acme", simulator.RunnerGroup{Name: "Third", Repositories: []string{"acme/app"}, Public: true})
		github.Publish("acme/open", true)
		for name, tc := range map[string]struct {
			client *Client
			want   []Group
		}{
			"an organization": {organization, []Group{{ID: 1, Name: "Default", Default: true}, {ID: second, Name: "Second"},
				{ID: 3, Name: "Third", Public: true, Chosen: true}}},
			"a repository":        {at(t, github, "acme/app"), []Group{{ID: 1, Name: "Default", Default: true, Chosen: true}}},
			"a public repository": {at(t, github, "acme/open"), []Group{{ID: 1, Name: "Default", Default: true, Public: true, Chosen: true}}},
		} {
			if got, err := tc.client.Groups(t.Context()); err != nil || !slices.Equal(got, tc.want) {
				t.Errorf("%s: %+v, %v; want %+v", name, got, err, tc.want)
			}
		}
		if got, err := at(t, github, "acme/app").Admitted(t.Context(), 1); err != nil || !slices.Equal(got, []int64{github.Number("acme/app")}) {
			t.Errorf("the group of a repository admits %v, %v; want the repository", got, err)
		}
	})
}

// TestAGroupIsChosenByOneWordAlone: one that is open to each private repository has no list of
// them, and one that is open to whom only a new word says may be open to all.
func TestAGroupIsChosenByOneWordAlone(t *testing.T) {
	for visibility, chosen := range map[string]bool{"selected": true, "all": false, "private": false, "new": false} {
		synctest.Test(t, func(t *testing.T) {
			c := clientOf(t, answers{listGroups: says(http.StatusOK, `{"total_count":1,"runner_groups":[{"id":2,"name":"Second",
				"default":false,"visibility":"`+visibility+`","allows_public_repositories":false}]}`)})
			c.at.Scope = address.Organization
			if got, err := c.Groups(t.Context()); err != nil || len(got) != 1 || got[0].Chosen != chosen {
				t.Errorf("%s: %+v, %v; want it chosen: %t", visibility, got, err, chosen)
			}
		})
	}
}

// TestEveryPageOfAGroupIsRead, and no more of them than there are.
func TestEveryPageOfAGroupIsRead(t *testing.T) {
	for _, many := range []int{1, 100, 101, 250} {
		simulated(t, asMeasured, func(t *testing.T, github *simulator.GitHub, c *Client) {
			var names []string
			var want []int64
			for n := range many {
				names = append(names, fmt.Sprintf("acme/app-%d", n))
				want = append(want, github.Number(names[n]))
			}
			github.Group("acme", simulator.RunnerGroup{Name: "Second", Repositories: names})
			if got, err := c.Admitted(t.Context(), second); err != nil || !slices.Equal(got, want) {
				t.Errorf("%d of %d repositories, %v; want each, in its order", len(got), many, err)
			}
			if asked := len(github.Calls()); asked != (many+99)/100 {
				t.Errorf("%d requests for %d repositories; want one for each hundred", asked, many)
			}
		})
	}
}

// TestWhatDoesNotSayWhatItIsIsRefused: a public repository and an open group would else pass
// for closed ones, and a runner at work for one that rests.
func TestWhatDoesNotSayWhatItIsIsRefused(t *testing.T) {
	const groupWords, runnerWords = "it has no id, no name, or does not say whom a group admits", "it has no id, no name, or does not say how a runner stands"
	group := func(fields string) string { return `{"total_count":1,"runner_groups":[{` + fields + `}]}` }
	runner := func(fields string) string { return `{"total_count":1,"runners":[{` + fields + `}]}` }
	for name, tc := range map[string]struct{ use, request, body, words string }{
		"a repository that may be public":  {"Address", readAddress, `{"id":31}`, "it has no id, or does not say whether it is private"},
		"a repository with no number":      {"Address", readAddress, `{"private":true}`, "it has no id, or does not say whether it is private"},
		"a group that may admit public":    {"Groups, of an organization", listGroups, group(`"id":2,"name":"Second","default":false,"visibility":"all"`), groupWords},
		"a group that may be open to all":  {"Groups, of an organization", listGroups, group(`"id":2,"name":"Second","default":false,"allows_public_repositories":false`), groupWords},
		"a group that may be the default":  {"Groups, of an organization", listGroups, group(`"id":2,"name":"Second","visibility":"all","allows_public_repositories":false`), groupWords},
		"a group with no name":             {"Groups, of an organization", listGroups, group(`"id":2,"default":false,"visibility":"all","allows_public_repositories":false`), groupWords},
		"a group with no number":           {"Groups, of an organization", listGroups, group(`"name":"Second","default":false,"visibility":"all","allows_public_repositories":false`), groupWords},
		"a runner that may be online":      {"RunnersOf", listRunners, runner(`"id":5,"name":"runner","busy":false`), runnerWords},
		"a runner that may be at work":     {"RunnersOf", listRunners, runner(`"id":5,"name":"runner","status":"online"`), runnerWords},
		"a runner with no name":            {"RunnersOf", listRunners, runner(`"id":5,"status":"online","busy":false`), runnerWords},
		"a runner with no number":          {"RunnersOf", listRunners, runner(`"name":"runner","status":"online","busy":false`), runnerWords},
		"a page that is no answer of them": {"Address", readAddress, `<html>`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if e := asOurs(t, failure(t, tc.use, answers{tc.request: says(http.StatusOK, tc.body)})); !errors.Is(e, ErrMalformed) || e.Words != tc.words {
				t.Errorf("%v; want “%v: %s”", e, ErrMalformed, tc.words)
			}
		})
	}
}

// TestARunnerIsOfItsSet: the list of GitHub has every runner of the address. The number that is
// told is the one by which it is removed.
func TestARunnerIsOfItsSet(t *testing.T) {
	simulated(t, asMeasured, func(t *testing.T, github *simulator.GitHub, c *Client) {
		sets := []Set{made(t, c, 1, "first", "first"), made(t, c, 1, "other", "other")}
		start := func(set Set, name string) *simulator.Runner {
			jit, err := c.NewRunner(t.Context(), set.ID, name, "_work")
			if err != nil {
				t.Fatal(err)
			}
			runner, err := github.StartRunner(jit.Encoded.Reveal())
			if err != nil {
				t.Fatal(err)
			}
			return runner
		}
		start(sets[1], "stopped").Stop()
		start(sets[0], "at rest")
		start(sets[0], "dead").Stop()
		<-time.After(time.Minute)
		for n, want := range [][]RunnerAt{{{ID: 2, Name: "at rest", Online: true}, {ID: 3, Name: "dead"}}, {{ID: 1, Name: "stopped"}}} {
			got, err := c.RunnersOf(t.Context(), sets[n].ID)
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("the set %s has %+v, %v; want %+v", sets[n].Name, got, err, want)
			}
			for _, one := range got {
				if err := c.RemoveRunner(t.Context(), one.ID); err != nil {
					t.Errorf("%s: %v", one.Name, err)
				}
			}
		}
	})
}

// TestARunnerIsToldAsItStands: one that left since it was listed is not told, and one whose state
// has a new name is not taken for gone.
func TestARunnerIsToldAsItStands(t *testing.T) {
	listed := func(status, busy string) string {
		return `{"total_count":1,"runners":[{"id":1005,"name":"runner","status":"` + status + `","busy":` + busy + `}]}`
	}
	for name, tc := range map[string]struct {
		listed, found string
		want          []RunnerAt
	}{
		"at work":     {listed("online", "true"), `{"count":1,"value":[{"id":5,"runnerScaleSetId":7}]}`, []RunnerAt{{5, "runner", true, true}}},
		"a new state": {listed("asleep", "false"), `{"count":1,"value":[{"id":5,"runnerScaleSetId":7}]}`, []RunnerAt{{5, "runner", true, false}}},
		"of no set":   {listed("online", "false"), `{"count":1,"value":[{"id":5}]}`, nil},
		"left":        {listed("online", "false"), `{"count":0,"value":[]}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := clientOf(t, answers{listRunners: says(http.StatusOK, tc.listed), findRunner: says(http.StatusOK, tc.found)})
				if got, err := c.RunnersOf(t.Context(), 7); err != nil || !slices.Equal(got, tc.want) {
					t.Errorf("%+v, %v; want %+v", got, err, tc.want)
				}
			})
		})
	}
}

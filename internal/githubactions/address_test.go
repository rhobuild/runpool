// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// first keeps where the first request goes, and finds nothing there.
type first struct{ at string }

func (f *first) RoundTrip(req *http.Request) (*http.Response, error) {
	if f.at == "" {
		f.at = req.URL.String()
	}
	return &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{}, Request: req, Body: io.NopCloser(strings.NewReader(""))}, nil
}

// TestTheClientOfGitHubReadsAnAddressAsWeDo: it reads the address again by itself, for the scope
// and for the place of the API, and its first request shows both. A call of ours goes to the
// same place.
func TestTheClientOfGitHubReadsAnAddressAsWeDo(t *testing.T) {
	for raw, api := range map[string]string{
		"https://github.com/acme/app.git":          "https://api.github.com/repos/acme/app",
		"https://github.com/orgs/acme":             "https://api.github.com/orgs/acme",
		"https://github.com/Enterprises/acme":      "https://api.github.com/enterprises/acme",
		"https://eu.GHE.com/acme/app":              "https://api.eu.ghe.com/repos/acme/app",
		"https://ghe.example.com/enterprises/acme": "https://ghe.example.com/api/v3/enterprises/acme",
		"https://github.com.example.org/acme":      "https://github.com.example.org/api/v3/orgs/acme",
	} {
		theirs, ours := &first{}, &first{}
		at := func(by *first) *Client {
			c, err := NewClient(ClientConfig{ConfigURL: raw, Credential: credential.Secret{Token: secret.Hide("t0ken")}, Transport: by})
			if err != nil {
				t.Fatalf("a client for %q: %v", raw, err)
			}
			return c
		}
		removed := at(theirs).RemoveRunner(t.Context(), 5)
		_, listed := at(ours).Groups(t.Context())
		if !errors.Is(removed, ErrNotFound) || !errors.Is(listed, ErrNotFound) {
			t.Errorf("%q: %v, %v; want “%v”", raw, removed, listed, ErrNotFound)
		}
		if theirs.at != api+"/actions/runners/registration-token" || !strings.HasPrefix(ours.at, api) {
			t.Errorf("%q: the client asks %q, and we ask %q; want both at %q", raw, theirs.at, ours.at, api)
		}
	}
}

// TestARenamedRepositoryIsTheSame: what is kept by its number is found again, also while the
// configuration has its former name.
func TestARenamedRepositoryIsTheSame(t *testing.T) {
	simulated(t, func(t *testing.T, github *simulator.GitHub, _ *Client) {
		former := at(t, github, "acme/app")
		want := Address{Number: github.Number("acme/app")}
		github.Rename("acme/app", "acme/tool")
		for name, c := range map[string]*Client{"its former name": former, "its new one": at(t, github, "acme/tool")} {
			if got, err := c.Address(t.Context()); err != nil || got != want {
				t.Errorf("by %s: %+v, %v; want %+v", name, got, err, want)
			}
		}
	})
}

// TestAGroupSaysWhomItAdmits, by which nobody serves the jobs of strangers unawares. That of a
// repository is open to it alone, and is public when the repository is.
func TestAGroupSaysWhomItAdmits(t *testing.T) {
	simulated(t, func(t *testing.T, github *simulator.GitHub, organization *Client) {
		github.Publish("acme/open", true)
		github.Group("acme", simulator.RunnerGroup{Name: "Third", Repositories: []string{"acme/open"}, Public: true})
		for group, tc := range map[int]struct {
			client *Client
			want   []Group
		}{
			3: {organization, []Group{{ID: 1, Name: "Default", Default: true}, {ID: second, Name: "Second"}, {ID: 3, Name: "Third", Public: true, Chosen: true}}},
			1: {at(t, github, "acme/open"), []Group{{ID: 1, Name: "Default", Default: true, Public: true, Chosen: true}}},
		} {
			if got, err := tc.client.Groups(t.Context()); err != nil || !slices.Equal(got, tc.want) {
				t.Errorf("the groups are %+v, %v; want %+v", got, err, tc.want)
			}
			if got, err := tc.client.Admitted(t.Context(), group); err != nil || !slices.Equal(got, []int64{github.Number("acme/open")}) {
				t.Errorf("the group %d admits %v, %v; want the one repository", group, got, err)
			}
		}
	})
}

// TestARunnerIsToldAsItStands, or a set would be taken away from one at work. The list of GitHub
// has every runner of the address, under a number by which none is removed. One that left
// meanwhile is not told, and one whose state is new is not taken for gone.
func TestARunnerIsToldAsItStands(t *testing.T) {
	const listed = `{"total_count":5,"runners":[{"id":1001,"name":"at work","status":"online","busy":true},
		{"id":1002,"name":"asleep","status":"asleep","busy":false},{"id":1003,"name":"dead","status":"offline","busy":false},
		{"id":1004,"name":"of another set","status":"online","busy":false},{"id":1005,"name":"left","status":"online","busy":false}]}`
	registered := map[string]string{"at work": `{"id":1,"runnerScaleSetId":7}`, "asleep": `{"id":2,"runnerScaleSetId":7}`,
		"dead": `{"id":3,"runnerScaleSetId":7}`, "of another set": `{"id":4,"runnerScaleSetId":8}`}
	want := []RunnerAt{{ID: 1, Name: "at work", Online: true, Busy: true}, {ID: 2, Name: "asleep", Online: true}, {ID: 3, Name: "dead"}}
	synctest.Test(t, func(t *testing.T) {
		c := clientOf(t, answers{listRunners: says(http.StatusOK, listed), findRunner: func(w http.ResponseWriter, r *http.Request) {
			body := `{"count":0,"value":[]}`
			if one, there := registered[r.FormValue("agentName")]; there {
				body = `{"count":1,"value":[` + one + `]}`
			}
			says(http.StatusOK, body)(w, r)
		}})
		if got, err := c.RunnersOf(t.Context(), 7); err != nil || !slices.Equal(got, want) {
			t.Errorf("the set has the runners %+v, %v; want %+v", got, err, want)
		}
	})
}

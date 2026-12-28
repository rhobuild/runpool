// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// The requests of the client, as an http.ServeMux names them.
const (
	service      = "/tenant/_apis/runtime/"
	theSet       = service + "runnerscalesets/7"
	registering  = "POST /api/v3/repos/acme/app/actions/runners/registration-token"
	connecting   = "POST /api/v3/actions/runner-registration"
	findGroup    = "GET " + service + "runnergroups/"
	findSet      = "GET " + service + "runnerscalesets"
	createSet    = "POST " + service + "runnerscalesets"
	readSet      = "GET " + theSet
	updateSet    = "PATCH " + theSet
	deleteSet    = "DELETE " + theSet
	makeRunner   = "POST " + theSet + "/generatejitconfig"
	takeJobs     = "POST " + theSet + "/acquirejobs"
	open         = "POST " + theSet + "/sessions"
	renew        = "PATCH " + theSet + "/sessions/{session}"
	closeIt      = "DELETE " + theSet + "/sessions/{session}"
	poll         = "GET /queue"
	acknowledge  = "DELETE /queue/{message}"
	findRunner   = "GET /tenant/_apis/distributedtask/pools/0/agents"
	dropRunner   = "DELETE /tenant/_apis/distributedtask/pools/0/agents/{runner}"
	readAddress  = "GET /api/v3/repos/acme/app"
	listGroups   = "GET /api/v3/orgs/acme/actions/runner-groups"
	listAdmitted = "GET /api/v3/orgs/acme/actions/runner-groups/{group}/repositories"
	listRunners  = "GET /api/v3/repos/acme/app/actions/runners"
)

// marked is in what no error and no log may repeat, as example.com is: each
// credential, and what a URL has beside its host.
const marked = "marked"

const openSession = `{"sessionId":"6f1c7f0e-6d5c-4d0b-9d5b-0a1b2c3d4e5f","messageQueueAccessToken":"` + marked + `-token",
	"messageQueueUrl":"http://example.com/queue?of=` + marked + `-query","statistics":{"totalAssignedJobs":1}}`

// newSet is one that was made with the label "java", and oldSet one that permits what a
// set may not.
const (
	newSet = `{"id":7,"name":"new","runnerGroupId":1,"labels":[{"name":"java"}],"RunnerSetting":{"disableUpdate":true}}`
	oldSet = `{"id":7,"name":"old","runnerGroupId":1}`
)

// answers is what GitHub says to each request.
type answers = map[string]http.HandlerFunc

// whenAllGoesWell is the answer to each request. A set named "old" is there.
var whenAllGoesWell = answers{
	findGroup: says(http.StatusOK, `{"count":1,"value":[{"id":1,"name":"Default","isDefaultGroup":true}]}`),
	findSet: func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("name") == "old" {
			says(http.StatusOK, `{"count":1,"value":[`+oldSet+`]}`)(w, r)
			return
		}
		says(http.StatusOK, `{"count":0,"value":[]}`)(w, r)
	},
	createSet:  says(http.StatusOK, newSet),
	readSet:    says(http.StatusOK, oldSet),
	updateSet:  says(http.StatusOK, `{"id":7,"name":"old","RunnerSetting":{"disableUpdate":true}}`),
	deleteSet:  says(http.StatusNoContent, ""),
	makeRunner: says(http.StatusOK, `{"runner":{"id":5,"name":"runner"},"encodedJITConfig":"`+marked+`-credential"}`),
	takeJobs:   says(http.StatusOK, `{"count":1,"value":[11]}`),
	open:       says(http.StatusOK, openSession),
	renew:      says(http.StatusOK, openSession),
	closeIt:    says(http.StatusNoContent, ""),
	poll: says(http.StatusOK, `{"messageId":3,"messageType":"RunnerScaleSetJobMessages",
		"body":"[{\"messageType\":\"JobAvailable\",\"jobId\":\"a\",\"runnerRequestId\":11}]"}`),
	acknowledge: says(http.StatusNoContent, ""),
	findRunner:  says(http.StatusOK, `{"count":1,"value":[{"id":5,"name":"runner"}]}`),
	dropRunner:  says(http.StatusNoContent, ""),
	readAddress: says(http.StatusOK, `{"id":31,"private":true}`),
	listGroups: says(http.StatusOK, `{"total_count":1,"runner_groups":[{"id":2,"name":"Second","default":false,
		"visibility":"selected","allows_public_repositories":false}]}`),
	listAdmitted: says(http.StatusOK, `{"total_count":1,"repositories":[{"id":31}]}`),
	listRunners:  says(http.StatusOK, `{"total_count":1,"runners":[{"id":5,"name":"runner","status":"online","busy":false}]}`),
}

// usage is one way in which the program asks GitHub, with its last request.
type usage struct {
	name, request string
	ask           func(context.Context, *Client) error
}

var uses = []usage{
	{"RunnerGroupID", findGroup, func(ctx context.Context, c *Client) error { _, err := c.RunnerGroupID(ctx, ""); return err }},
	{"RunnerGroupID, with a token to get", registering, func(ctx context.Context, c *Client) error { _, err := c.RunnerGroupID(ctx, ""); return err }},
	{"ScaleSetByName", findSet, func(ctx context.Context, c *Client) error { _, _, err := c.ScaleSetByName(ctx, "", "old"); return err }},
	{"EnsureScaleSet, of a new one", createSet, ensure("new")},
	{"EnsureScaleSet, of an old one", updateSet, ensure("old")},
	{"MakeSet", createSet, func(ctx context.Context, c *Client) error {
		_, err := c.MakeSet(ctx, 1, "new", []string{"java"})
		return err
	}},
	{"SetNamed", findSet, func(ctx context.Context, c *Client) error { _, _, err := c.SetNamed(ctx, 1, "old"); return err }},
	{"SetByID", readSet, func(ctx context.Context, c *Client) error { _, _, err := c.SetByID(ctx, 7); return err }},
	{"SetsOf", findSet, func(ctx context.Context, c *Client) error { _, err := c.SetsOf(ctx, 1); return err }},
	{"DeleteScaleSet", deleteSet, func(ctx context.Context, c *Client) error { return c.DeleteScaleSet(ctx, 7) }},
	{"GenerateJITConfig", makeRunner, func(ctx context.Context, c *Client) error {
		_, err := c.GenerateJITConfig(ctx, 7, "runner", "_work")
		return err
	}},
	{"NewRunner", makeRunner, func(ctx context.Context, c *Client) error {
		_, err := c.NewRunner(ctx, 7, "runner", "_work")
		return err
	}},
	{"RunnerNamed", findRunner, func(ctx context.Context, c *Client) error { _, _, err := c.RunnerNamed(ctx, "runner"); return err }},
	{"RemoveRunner", dropRunner, func(ctx context.Context, c *Client) error { return c.RemoveRunner(ctx, 5) }},
	{"Address", readAddress, func(ctx context.Context, c *Client) error { _, err := c.Address(ctx); return err }},
	{"Groups", listGroups, func(ctx context.Context, c *Client) error { _, err := ofOrganization(c).Groups(ctx); return err }},
	{"Groups, of a repository", findGroup, func(ctx context.Context, c *Client) error { _, err := c.Groups(ctx); return err }},
	{"Admitted", listAdmitted, func(ctx context.Context, c *Client) error { _, err := ofOrganization(c).Admitted(ctx, 2); return err }},
	{"RunnersOf", listRunners, func(ctx context.Context, c *Client) error { _, err := c.RunnersOf(ctx, 7); return err }},
	{"RunnersOf, with the set of each", findRunner, func(ctx context.Context, c *Client) error { _, err := c.RunnersOf(ctx, 7); return err }},
	{"OpenSession", open, func(ctx context.Context, c *Client) error { _, err := c.OpenSession(ctx, 7, "owner"); return err }},
	{"Receive", poll, during(func(ctx context.Context, s *Session) error { _, err := s.Receive(ctx); return err })},
	{"Receive, with an offer", takeJobs, during(func(ctx context.Context, s *Session) error {
		m, err := s.Receive(ctx)
		if err != nil {
			return err
		}
		return m.AcquireError
	})},
	{"Poll", poll, during(func(ctx context.Context, s *Session) error { _, err := s.Poll(ctx, 1); return err })},
	{"Poll, with an offer", takeJobs, during(func(ctx context.Context, s *Session) error {
		u, err := s.Poll(ctx, 1)
		if err != nil {
			return err
		}
		return u.AcquireError
	})},
	{"Handled", acknowledge, during(func(ctx context.Context, s *Session) error { return s.Handled(ctx, 3) })},
	{"Acknowledge", acknowledge, during(func(ctx context.Context, s *Session) error { return s.Acknowledge(ctx, 3) })},
	{"Close", closeIt, during(func(ctx context.Context, s *Session) error { return s.Close(ctx) })},
	{"Leave", closeIt, during(func(ctx context.Context, s *Session) error { return s.Leave(ctx) })},
}

func ensure(name string) func(context.Context, *Client) error {
	return func(ctx context.Context, c *Client) error {
		_, err := c.EnsureScaleSet(ctx, "", name, 0, true, func() error { return nil })
		return err
	}
}

func during(ask func(context.Context, *Session) error) func(context.Context, *Client) error {
	return func(ctx context.Context, c *Client) error {
		s, err := c.OpenSession(ctx, 7, "owner")
		if err != nil {
			return err
		}
		return ask(ctx, s)
	}
}

// ofOrganization is a client of the whole organization, which only one has groups to list.
func ofOrganization(c *Client) *Client {
	whole := *c
	whole.at = address.Address{Scope: address.Organization, Host: c.at.Host, Owner: c.at.Owner}
	return &whole
}

// serverOf makes a GitHub that answers the given requests in another way.
func serverOf(t *testing.T, changed answers) *httptest.Server {
	t.Helper()
	good, bad := http.NewServeMux(), http.NewServeMux()
	for request, answer := range whenAllGoesWell {
		good.HandleFunc(request, answer)
	}
	for request, answer := range changed {
		bad.HandleFunc(request, answer)
	}
	well := authenticating(good.ServeHTTP)
	return httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, request := bad.Handler(r); request != "" {
			bad.ServeHTTP(w, r)
			return
		}
		well.ServeHTTP(w, r)
	}))
}

// authenticating answers the requests that authenticate a client, of a token
// or of an App, and gives every other one to next.
func authenticating(next http.HandlerFunc) http.Handler {
	part := base64.RawURLEncoding.EncodeToString
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/access_tokens"), strings.HasSuffix(r.URL.Path, "/registration-token"):
			says(http.StatusCreated, `{"token":"`+marked+`-given"}`)(w, r)
		case strings.HasSuffix(r.URL.Path, "/runner-registration"):
			token := part([]byte(`{"alg":"none"}`)) + "." + part(fmt.Appendf(nil, `{"exp":%d}`, time.Now().Add(time.Hour).Unix())) + "."
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			}
			says(http.StatusOK, fmt.Sprintf(`{"url":"%s://%s/tenant","token":%q}`, scheme, r.Host, token))(w, r)
		default:
			next(w, r)
		}
	})
}

// unsealed carries the requests with no TLS, which would take most of the time of these tests.
type unsealed struct{ *http.Transport }

func (u unsealed) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme == "https" {
		r = r.Clone(r.Context())
		r.URL.Scheme = "http"
	}
	return u.Transport.RoundTrip(r)
}

// clientOf makes a client of that GitHub. It runs in a bubble, where the pauses of the
// client take no time.
func clientOf(t *testing.T, changed answers) *Client {
	t.Helper()
	return clientWith(t, credential.Secret{Token: secret.Hide(marked + "-credential")}, changed)
}

func clientWith(t *testing.T, used credential.Secret, changed answers) *Client {
	t.Helper()
	// Each request has a connection of its own. When one that was kept turns out to be
	// closed, net/http asks again by itself for what only reads.
	transport := serverOf(t, changed).Client().Transport.(*http.Transport)
	transport.DisableKeepAlives = true
	client, err := NewClient(ClientConfig{ConfigURL: "https://example.com/acme/app", Credential: used, Transport: unsealed{transport}})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// useOf gives the use of a name.
func useOf(t *testing.T, name string) func(context.Context, *Client) error {
	t.Helper()
	at := slices.IndexFunc(uses, func(u usage) bool { return u.name == name })
	if at < 0 {
		t.Fatalf("no use has the name %q", name)
	}
	return uses[at].ask
}

// failure gives the error of one of the uses, with a client of its own, after the time that it
// took on the clock of the bubble.
func failure(t *testing.T, use string, changed answers) (took time.Duration, got error) {
	t.Helper()
	ask := useOf(t, use)
	synctest.Test(t, func(t *testing.T) {
		client, begun := clientOf(t, changed), time.Now()
		got = ask(t.Context(), client)
		took = time.Since(begun)
	})
	return took, got
}

// asOurs gives the Error that an error is. One of the client below may have a secret in it.
func asOurs(t *testing.T, err error) *Error {
	t.Helper()
	e, ours := errors.AsType[*Error](err)
	if !ours || error(e) != err { //nolint:errorlint // one that wraps ours says more than ours does
		t.Fatalf("error = %#v; want one of ours", err)
	}
	return e
}

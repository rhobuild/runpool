// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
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
	service     = "/tenant/_apis/runtime/"
	theSet      = service + "runnerscalesets/7"
	registering = "POST /api/v3/repos/acme/app/actions/runners/registration-token"
	connecting  = "POST /api/v3/actions/runner-registration"
	findGroup   = "GET " + service + "runnergroups/"
	findSet     = "GET " + service + "runnerscalesets"
	createSet   = "POST " + service + "runnerscalesets"
	readSet     = "GET " + theSet
	updateSet   = "PATCH " + theSet
	deleteSet   = "DELETE " + theSet
	makeRunner  = "POST " + theSet + "/generatejitconfig"
	takeJobs    = "POST " + theSet + "/acquirejobs"
	open        = "POST " + theSet + "/sessions"
	renew       = "PATCH " + theSet + "/sessions/{session}"
	closeIt     = "DELETE " + theSet + "/sessions/{session}"
	poll        = "GET /queue"
	acknowledge = "DELETE /queue/{message}"
	findRunner  = "GET /tenant/_apis/distributedtask/pools/0/agents"
	dropRunner  = "DELETE /tenant/_apis/distributedtask/pools/0/agents/{runner}"

	readAddress  = "GET /api/v3/repos/acme/app"
	listRunners  = "GET /api/v3/repos/acme/app/actions/runners"
	listGroups   = "GET /api/v3/orgs/acme/actions/runner-groups"
	listAdmitted = "GET /api/v3/orgs/acme/actions/runner-groups/2/repositories"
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

// whenAllGoesWell is the answer to each request. A set named "old" is there.
var whenAllGoesWell = map[string]http.HandlerFunc{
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
	listRunners: says(http.StatusOK, `{"total_count":1,"runners":[{"id":5,"name":"runner","status":"online","busy":false}]}`),
	listGroups: says(http.StatusOK, `{"total_count":1,"runner_groups":[{"id":2,"name":"Second","default":false,
		"visibility":"selected","allows_public_repositories":false}]}`),
	listAdmitted: says(http.StatusOK, `{"total_count":1,"repositories":[{"id":31}]}`),
}

func says(status int, body string, headers ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}
}

// dies ends the connection with no answer, and cut does it half way through one.
func dies(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }

func cut(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		says(status, body, "Content-Length", "1000")(w, r)
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
}

// usage is one way in which the program asks GitHub, with its last request. The
// name begins with that of the method.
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
	{"Groups", findGroup, func(ctx context.Context, c *Client) error { _, err := c.Groups(ctx); return err }},
	{"Groups, of an organization", listGroups, inOrganization(func(ctx context.Context, c *Client) error { _, err := c.Groups(ctx); return err })},
	{"Admitted", readAddress, func(ctx context.Context, c *Client) error { _, err := c.Admitted(ctx, 1); return err }},
	{"Admitted, of an organization", listAdmitted, inOrganization(func(ctx context.Context, c *Client) error {
		_, err := c.Admitted(ctx, 2)
		return err
	})},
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

// useOf gives the use of a name.
func useOf(t *testing.T, name string) func(context.Context, *Client) error {
	t.Helper()
	at := slices.IndexFunc(uses, func(u usage) bool { return u.name == name })
	if at < 0 {
		t.Fatalf("no use has the name %q", name)
	}
	return uses[at].ask
}

func ensure(name string) func(context.Context, *Client) error {
	return func(ctx context.Context, c *Client) error {
		_, err := c.EnsureScaleSet(ctx, "", name, 0, true, func() error { return nil })
		return err
	}
}

// inOrganization asks as a client of the whole organization.
func inOrganization(ask func(context.Context, *Client) error) func(context.Context, *Client) error {
	return func(ctx context.Context, c *Client) error {
		whole := *c
		whole.at = address.Address{Scope: address.Organization, Host: c.at.Host, Owner: c.at.Owner}
		return ask(ctx, &whole)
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

// serverOf makes a GitHub that answers the given requests in another way.
func serverOf(t *testing.T, changed map[string]http.HandlerFunc) *httptest.Server {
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

// clientOf makes a client of that GitHub. It runs in a bubble, where the pauses of the
// client take no time.
func clientOf(t *testing.T, changed map[string]http.HandlerFunc) *Client {
	t.Helper()
	return clientWith(t, credential.Secret{Token: secret.Hide(marked + "-credential")}, changed)
}

func clientWith(t *testing.T, used credential.Secret, changed map[string]http.HandlerFunc) *Client {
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

// unsealed carries the requests with no TLS, which would take most of the time of these tests.
type unsealed struct{ *http.Transport }

func (u unsealed) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme == "https" {
		r = r.Clone(r.Context())
		r.URL.Scheme = "http"
	}
	return u.Transport.RoundTrip(r)
}

// failure gives the error of one of the uses, with a client of its own.
func failure(t *testing.T, use string, changed map[string]http.HandlerFunc) error {
	t.Helper()
	_, err := lasting(t, use, changed)
	return err
}

// lasting is failure with the time that the use took, on the clock of the bubble.
func lasting(t *testing.T, use string, changed map[string]http.HandlerFunc) (took time.Duration, got error) {
	t.Helper()
	ask := useOf(t, use)
	synctest.Test(t, func(t *testing.T) {
		client, begun := clientOf(t, changed), time.Now()
		got = ask(t.Context(), client)
		took = time.Since(begun)
	})
	return took, got
}

// TestEachUseGoesWell, so that what the other tests change is what fails, and
// each method that may fail is among the uses.
func TestEachUseGoesWell(t *testing.T) {
	named := map[string]bool{}
	for _, u := range uses {
		if err := failure(t, u.name, nil); err != nil {
			t.Errorf("%s: %v", u.name, err)
		}
		method, _, _ := strings.Cut(u.name, ",")
		named[method] = true
	}
	for _, of := range []reflect.Type{reflect.TypeFor[*Client](), reflect.TypeFor[*Session]()} {
		for method := range of.Methods() {
			out := method.Type.NumOut()
			if out > 0 && method.Type.Out(out-1) == reflect.TypeFor[error]() && !named[method.Name] {
				t.Errorf("%s of %s may fail, and is not among the uses", method.Name, of)
			}
		}
	}
}

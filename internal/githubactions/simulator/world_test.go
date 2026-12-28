// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package simulator_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

const (
	owner      = "acme"
	repository = "acme/app"
	// next is when a poll that follows another has surely been answered.
	next = time.Second
)

// world is one simulated GitHub and the ways to it, inside a bubble.
type world struct {
	*testing.T
	*simulator.GitHub
	via http.RoundTripper
}

// bubble runs a test against GitHub as it was measured, with what the test
// changes of it.
func bubble(t *testing.T, change func(*simulator.Behavior), body func(*testing.T, *world)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		behavior := simulator.Measured()
		if change != nil {
			change(&behavior)
		}
		gh := simulator.New(behavior)
		body(t, &world{T: t, GitHub: gh, via: gh.Transport(t)})
	})
}

// pass lets the simulated clock go on, with all that is to happen meanwhile. It
// belongs to a world, so nothing outside a bubble can wait by it.
func (w *world) pass(d time.Duration) {
	time.Sleep(d) //nolint:forbidigo // in a bubble it moves the simulated clock, and waits for no machine
}

// client is the product's own, for one address.
func (w *world) client(address string) *githubactions.Client {
	w.Helper()
	return w.clientWith(address, credential.Secret{Token: secret.Hide(simulator.Token)})
}

func (w *world) clientWith(address string, used credential.Secret) *githubactions.Client {
	w.Helper()
	c, err := githubactions.NewClient(githubactions.ClientConfig{
		ConfigURL: "https://github.com/" + address, Credential: used, Transport: w.via})
	if err != nil {
		w.Fatal(err)
	}
	w.Cleanup(c.Close)
	return c
}

// listener is a set of the product with its session open.
type listener struct {
	*githubactions.Session
	w      *world
	client *githubactions.Client
	set    int
}

// listen makes a set at an address, whose one label is its name, and opens its
// session.
func (w *world) listen(address, name string) *listener {
	w.Helper()
	c := w.client(address)
	set, err := c.EnsureScaleSet(w.Context(), "", name, 0, false, func() error { return nil })
	if err != nil {
		w.Fatal(err)
	}
	return w.open(c, set.ID)
}

func (w *world) open(c *githubactions.Client, set int) *listener {
	w.Helper()
	s, err := c.OpenSession(w.Context(), set, "test")
	if err != nil {
		w.Fatal(err)
	}
	return &listener{Session: s, w: w, client: c, set: set}
}

// poll announces a number and gives the message that comes, acknowledged, or
// nil. A failure does not end the test, since a test may poll beside its own
// goroutine.
func (l *listener) poll(number int) *githubactions.Message {
	l.w.Helper()
	m := l.peek(number)
	if m != nil {
		if err := l.Acknowledge(l.w.Context(), m.ID); err != nil {
			l.w.Error(err)
		}
	}
	return m
}

// peek is poll without the acknowledgement.
func (l *listener) peek(number int) *githubactions.Message {
	l.w.Helper()
	l.SetCapacity(number)
	m, err := l.Receive(l.w.Context())
	if err != nil {
		l.w.Error(err)
	}
	return m
}

// told polls until a message comes.
func (l *listener) told(number int) *githubactions.Message {
	l.w.Helper()
	for range 20 {
		if m := l.poll(number); m != nil {
			return m
		}
	}
	l.w.Fatal("no message came in 20 polls")
	return nil
}

// runner registers a runner for the set and starts it.
func (l *listener) runner(name string) *simulator.Runner {
	l.w.Helper()
	jit, err := l.client.GenerateJITConfig(l.w.Context(), l.set, name, "_work")
	if err != nil {
		l.w.Fatal(err)
	}
	r, err := l.w.StartRunner(jit.Encoded.Reveal())
	if err != nil {
		l.w.Fatal(err)
	}
	return r
}

// service is the Actions service of one address, asked with no client.
type service struct {
	w     *world
	token string
}

const (
	api    = "https://api.github.com"
	tenant = "https://broker.actions.githubusercontent.com/rest/_apis"
	sets   = tenant + "/runtime/runnerscalesets"
)

func (w *world) service(address string) *service {
	w.Helper()
	path := "/orgs/" + address
	if strings.Contains(address, "/") {
		path = "/repos/" + address
	}
	_, registration := w.ask("Bearer "+simulator.Token, http.MethodPost, api+path+"/actions/runners/registration-token", nil)
	_, connection := w.ask("RemoteAuth "+text(registration["token"]), http.MethodPost, api+"/actions/runner-registration",
		map[string]any{"url": "https://github.com/" + address, "runner_event": "register"})
	return &service{w: w, token: text(connection["token"])}
}

func text(v any) string {
	s, _ := v.(string)
	return s
}

func (s *service) ask(method, url string, body any) (int, map[string]any) {
	s.w.Helper()
	return s.w.ask("Bearer "+s.token, method, url, body)
}

// make makes a set with labels, in the default group or another one.
func (s *service) make(group int, name string, labels ...string) (int, map[string]any) {
	s.w.Helper()
	asked := []map[string]string{}
	for _, l := range labels {
		asked = append(asked, map[string]string{"type": "System", "name": l})
	}
	return s.ask(http.MethodPost, sets, map[string]any{"name": name, "runnerGroupId": group, "labels": asked})
}

// ask sends one request as it is, and gives the status and the body.
func (w *world) ask(authorization, method, url string, body any) (int, map[string]any) {
	w.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		w.Fatal(err)
	}
	r, err := http.NewRequestWithContext(w.Context(), method, url, bytes.NewReader(raw))
	if err != nil {
		w.Fatal(err)
	}
	r.Header.Set("Authorization", authorization)
	resp, err := w.via.RoundTrip(r)
	if err != nil {
		w.Fatal(err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		w.Fatal(err)
	}
	answer := map[string]any{}
	if len(got) > 0 {
		if err := json.Unmarshal(got, &answer); err != nil {
			w.Fatalf("%s %s: %v in %q", method, url, err, got)
		}
	}
	return resp.StatusCode, answer
}

// labelsOf are the names of the labels in the answer of a set.
func labelsOf(set map[string]any) []string {
	var names []string
	all, _ := set["labels"].([]any)
	for _, l := range all {
		one, _ := l.(map[string]any)
		names = append(names, text(one["name"]))
	}
	return names
}

// since is how long something took, in the simulated time.
func since(do func()) time.Duration {
	begin := time.Now()
	do()
	return time.Since(begin)
}

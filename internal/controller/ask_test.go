// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller/account"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
)

const (
	organization = "https://github.com/acme"
	// revoked is a token that the simulated GitHub does not know.
	revoked = "a-revoked-token"
)

// accountsOf gives the accounts of a configuration whose credential named token has its secret in
// a file. Others may read it, since a system may not say whether they do.
func accountsOf(t *testing.T, via http.RoundTripper, secret string) (accounts *account.Accounts, file string) {
	t.Helper()
	file = filepath.Join(t.TempDir(), "token")
	put(t, file, secret)
	accounts = account.New([]config.Credential{{Name: "token", GitHubTokenFile: file, UnsafeFilePermissions: true}},
		"test", via, slog.New(slog.DiscardHandler))
	t.Cleanup(accounts.Close)
	return accounts, file
}

func put(t *testing.T, file, secret string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(secret), 0o600); err != nil {
		t.Fatal(err)
	}
}

// hub is a GitHub and the accounts by which it is asked, in a bubble of its own.
type hub struct {
	*testing.T
	github   *simulator.GitHub
	via      http.RoundTripper
	accounts *account.Accounts
	file     string // of the credential named token
	// changes is done to each answer on its way, once it is there.
	changes func(*http.Response)
}

func meet(t *testing.T, behaves func(*simulator.Behavior), body func(h *hub)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		behavior := simulator.Measured()
		if behaves != nil {
			behaves(&behavior)
		}
		h := &hub{T: t, github: simulator.New(behavior)}
		h.via = h.github.Transport(t)
		h.accounts, h.file = accountsOf(t, h, simulator.Token)
		body(h)
	})
}

func (h *hub) RoundTrip(r *http.Request) (*http.Response, error) {
	answer, err := h.via.RoundTrip(r)
	if err == nil && h.changes != nil {
		h.changes(answer)
	}
	return answer, err
}

// at is who asks about an address by the credential named token.
func (h *hub) at(url string) scalesets.GitHub {
	h.Helper()
	g, err := Targets{h.accounts}.At(h.Context(), "token", url)
	if err != nil {
		h.Fatal(err)
	}
	return g
}

// calls is how many times GitHub was asked something.
func (h *hub) calls(route simulator.Route) (n int) {
	for _, call := range h.github.Calls() {
		if call.Route == route {
			n++
		}
	}
	return n
}

// says has GitHub's answers changed on their way: each odd text gives its place to the next one.
func (h *hub) says(texts ...string) {
	h.changes = func(r *http.Response) {
		said, err := io.ReadAll(r.Body)
		if err != nil {
			h.Error(err)
		}
		r.Body = io.NopCloser(strings.NewReader(strings.NewReplacer(texts...).Replace(string(said))))
		r.ContentLength = -1
	}
}

// shows fails the test when an error has a secret in its text.
func (h *hub) shows(err error) {
	h.Helper()
	for _, secret := range []string{simulator.Token, revoked} {
		if text := fmt.Sprintf("%v %+v", err, err); strings.Contains(text, secret) {
			h.Errorf("a secret is in %q", text)
		}
	}
}

// pass lets the clock of the bubble go on.
func (h *hub) pass(d time.Duration) { <-time.After(d) }

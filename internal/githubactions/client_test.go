// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// given is a transport that a test gives to the client.
type given struct {
	requests, closed atomic.Int32
}

func (g *given) RoundTrip(req *http.Request) (*http.Response, error) {
	g.requests.Add(1)
	return &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{}, Request: req,
		Body: io.NopCloser(strings.NewReader(""))}, nil
}

func (g *given) CloseIdleConnections() { g.closed.Add(1) }

// TestTheClientUsesTheTransportItIsGiven: each call goes by it, and Close
// reaches it through what the client puts around it.
func TestTheClientUsesTheTransportItIsGiven(t *testing.T) {
	for name, secret := range map[string]credential.Secret{
		"a token": {Token: secret.Hide("t0ken")},
		"an app":  {App: &credential.AppKey{ClientID: "Iv1.abc", InstallationID: 42, PrivateKey: privateKey(t)}},
	} {
		transport := &given{}
		client, err := NewClient(ClientConfig{ConfigURL: "https://github.com/acme/app", Credential: secret, Transport: transport})
		if err != nil {
			t.Fatal(err)
		}
		if err := client.RemoveRunner(t.Context(), 5); err == nil {
			t.Errorf("%s: a refused removal is no error", name)
		}
		if transport.requests.Load() == 0 {
			t.Errorf("%s: no request went by the transport that was given", name)
		}
		client.Close()
		if transport.closed.Load() == 0 {
			t.Errorf("%s: Close did not reach the transport", name)
		}
	}
}

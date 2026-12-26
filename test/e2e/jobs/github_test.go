// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package jobs_test

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"testing"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/live"
)

const (
	theApp = "RUNPOOL_CONTRACT_APP_CLIENT_ID"
	itsKey = "RUNPOOL_CONTRACT_APP_PRIVATE_KEY"
)

// gitHub is the place where the jobs are queued, and the App that both sides use there.
type gitHub struct {
	place *live.Place
	id    string
	key   secret.Text
}

func newGitHub(t *testing.T) *gitHub {
	t.Helper()
	g := &gitHub{id: os.Getenv(theApp), key: secret.Hide(os.Getenv(itsKey))}
	if g.id == "" || g.key.IsZero() {
		t.Skip("set " + theApp + " and " + itsKey + ": this queues jobs at GitHub")
	}
	// The programs that this one starts have no use for it.
	if err := os.Unsetenv(itsKey); err != nil {
		t.Fatal(err)
	}
	signer, err := signs(g.key)
	if err != nil {
		t.Fatal(err)
	}
	if g.place, err = live.New(t.Context(), live.Config{App: &scaleset.SignerJWTProvider{ClientID: g.id, Signer: signer}}); err != nil {
		t.Fatalf("the test organization is not as it has to be: %v", err) // of the REST API, whose errors name nothing
	}
	t.Cleanup(func() {
		ctx, done := after(t)
		defer done()
		g.check(t, g.place.Clear(ctx))
	})
	return g
}

// signs reads the key of an App, in the form in which GitHub gives it.
func signs(key secret.Text) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(key.Reveal()))
	if block == nil {
		return nil, errors.New("the key of the App is not in PEM")
	}
	read, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("the key of the App cannot be read") // and its error stays here
	}
	return read, nil
}

// client is the one of the controller, for the repository of the jobs.
func (g *gitHub) client(t *testing.T) *githubactions.Client {
	t.Helper()
	url, installation := g.place.Target(place.RepositoryA)
	client, err := githubactions.NewClient(githubactions.ClientConfig{
		ConfigURL: url, Subsystem: "jobs",
		Credential: credential.Secret{App: &credential.AppKey{ClientID: g.id, InstallationID: installation, PrivateKey: g.key}},
	})
	g.must(t, err)
	t.Cleanup(client.Close)
	return client
}

// check fails the test with an error, and tells no name that it has.
func (g *gitHub) check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Error(g.place.Public(err.Error()))
	}
}

// must ends the test with it.
func (g *gitHub) must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(g.place.Public(err.Error()))
	}
}

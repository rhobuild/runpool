// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package jobs_test

import (
	"errors"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/live"
)

// gitHub is the place where the jobs are queued, and the App that both sides use there.
type gitHub struct {
	place *live.Place
	app   live.App
}

func newGitHub(t *testing.T) *gitHub {
	t.Helper()
	app, err := live.Given()
	if errors.Is(err, live.ErrNoApp) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	g := &gitHub{app: app}
	if g.place, err = app.Open(t.Context()); err != nil {
		t.Fatalf("the test organization is not as it has to be: %v", err) // of the REST API, whose errors name nothing
	}
	t.Cleanup(func() {
		ctx, done := after(t)
		defer done()
		g.check(t, g.place.Clear(ctx))
	})
	return g
}

// client is the one of the controller, for the repository of the jobs.
func (g *gitHub) client(t *testing.T) *githubactions.Client {
	t.Helper()
	url, installation := g.place.Target(place.RepositoryA)
	client, err := githubactions.NewClient(githubactions.ClientConfig{
		ConfigURL: url, Subsystem: "jobs",
		Credential: credential.Secret{App: &credential.AppKey{ClientID: g.app.ID, InstallationID: installation, PrivateKey: g.app.Key}},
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

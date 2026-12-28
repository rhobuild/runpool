// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package jobs_test

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/live"
)

// gitHub is the place where the jobs are queued, and the App that both sides use there.
type gitHub struct {
	place *live.Place
	app   live.App
	mark  string // the profile of this run, whose name each of its scale sets has for a label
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
	g := &gitHub{app: app, mark: "jobs-" + strings.ToLower(rand.Text())[:10]}
	if g.place, err = app.Open(t.Context()); err != nil {
		t.Fatalf("the test organization is not as it has to be: %v", err) // of the REST API, whose errors name nothing
	}
	t.Cleanup(func() { // the jobs first, and then the sets that the controller left
		for _, clear := range []func(context.Context) error{g.place.Clear, func(ctx context.Context) error { return again(ctx, g.clear) }} {
			ctx, done := after(t)
			defer done()
			g.check(t, clear(ctx))
		}
	})
	return g
}

// sets are the scale sets of an address that have a label.
func (g *gitHub) sets(ctx context.Context, at place.Address, label string) ([]scaleset.RunnerScaleSet, error) {
	all, err := g.place.Sets(ctx, at)
	return slices.DeleteFunc(all, func(s scaleset.RunnerScaleSet) bool {
		return !slices.ContainsFunc(s.Labels, func(l scaleset.Label) bool { return l.Name == label })
	}), err
}

// clear removes each scale set of this run.
func (g *gitHub) clear(ctx context.Context) error {
	var stay []error
	for _, at := range []place.Address{place.RepositoryA, place.RepositoryB} {
		client, err := g.place.Client(at)
		if err != nil {
			return err
		}
		left, err := g.sets(ctx, at, g.mark)
		stay = append(stay, err)
		for _, one := range left {
			stay = append(stay, client.DeleteRunnerScaleSet(ctx, one.ID))
		}
	}
	return errors.Join(stay...)
}

// public takes out of a text what says which organization it is: its names, and the numbers by
// which GitHub knows the App and its installation there.
func (g *gitHub) public(text string) string {
	_, installation := g.place.Target(place.RepositoryA)
	return strings.NewReplacer(g.app.ID, "(app)", strconv.FormatInt(installation, 10), "(installation)").Replace(g.place.Public(text))
}

// check fails the test with an error, and tells no name that it has.
func (g *gitHub) check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Error(g.public(err.Error()))
	}
}

// must ends the test with it.
func (g *gitHub) must(t *testing.T, err error) {
	t.Helper()
	if g.check(t, err); err != nil {
		t.FailNow()
	}
}

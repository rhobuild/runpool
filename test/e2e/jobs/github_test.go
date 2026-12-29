// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package jobs_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/live"
)

// gitHub is the place where the jobs are queued, and the App that both sides use there.
type gitHub struct {
	place *live.Place
	app   live.App
	mark  string // begins the name of each profile of this run, and so a label of each of its scale sets
}

func newGitHub(ctx context.Context, t *testing.T, app live.App) *gitHub {
	t.Helper()
	// The two programs of a run make some 1,200 calls at most at this pace, of the 5,000 that the App has in an hour.
	at, err := app.Open(ctx, time.Second)
	if err != nil {
		t.Fatalf("the test organization is not as it has to be: %v", err) // of the REST API, whose errors name nothing
	}
	return &gitHub{place: at, app: app, mark: "jobs-" + strings.ToLower(rand.Text())[:10]}
}

// sets are the scale sets that this run has at an address, whatever their profile.
func (g *gitHub) sets(ctx context.Context, at place.Address) ([]scaleset.RunnerScaleSet, error) {
	all, err := g.place.Sets(ctx, at)
	return slices.DeleteFunc(all, func(s scaleset.RunnerScaleSet) bool {
		return !slices.ContainsFunc(s.Labels, func(l scaleset.Label) bool { return strings.HasPrefix(l.Name, g.mark) })
	}), err
}

// none is an error while GitHub has a scale set of this run, or does not say.
func (g *gitHub) none(ctx context.Context) error {
	for _, at := range []place.Address{place.RepositoryA, place.RepositoryB} {
		left, err := g.sets(ctx, at)
		if err == nil && len(left) > 0 {
			err = fmt.Errorf("GitHub has %d scale sets of this run in the %s", len(left), at)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// clear removes each scale set of this run, and is an error while there was one, so that it is asked again.
func (g *gitHub) clear(ctx context.Context) error {
	var stay []error
	for _, at := range []place.Address{place.RepositoryA, place.RepositoryB} {
		left, err := g.sets(ctx, at)
		if stay = append(stay, err); len(left) == 0 {
			continue
		}
		stay = append(stay, fmt.Errorf("GitHub had %d scale sets of this run in the %s", len(left), at))
		client, err := g.place.Client(at)
		if err != nil {
			return err
		}
		for _, one := range left {
			stay = append(stay, client.DeleteRunnerScaleSet(ctx, one.ID))
		}
	}
	return errors.Join(stay...)
}

// check fails the test with an error, and tells no name that it has. Once the time of a step has ended it
// says that, and leaves the step out when it may be.
func (g *gitHub) check(ctx context.Context, t *testing.T, err error) {
	t.Helper()
	if err == nil {
		return
	}
	over := context.Cause(ctx)
	if out, ok := errors.AsType[leftOut](over); ok {
		t.Log(g.place.Public(err.Error())) // since a fault too may take the time that was left
		t.Skip(out)
	}
	t.Error(g.place.Public(errors.Join(over, err).Error()))
}

// must ends the test with it.
func (g *gitHub) must(ctx context.Context, t *testing.T, err error) {
	t.Helper()
	if g.check(ctx, t, err); err != nil {
		t.FailNow()
	}
}

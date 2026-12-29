// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package jobs_test has Runpool serve jobs that GitHub sends, on this machine and as an operator has it:
// by the delivered Compose file and the commands of the program alone. What it writes goes to a public
// log, so it tells no name of GitHub's and nothing that a runner says.
package jobs_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/compose"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/live"
)

// inside is the image of a job that names a container: one with the certificates and the curl that its
// steps use.
const inside = "docker.io/library/buildpack-deps:trixie-curl@sha256:0ef1f7985094f84de459839374fcab108f9d03dd4b324b68bdc6daf7a7905f4c"

// Each step goes on from where the one before it left the machine and GitHub. One job goes through all of
// them: it begins by the first start of the controller, and ends well after a kill, a stop and another file.
func TestAnOperatorServesTheJobsOfGitHub(t *testing.T) {
	app, err := live.Given() // first, since it takes the key away from the programs that this starts
	if errors.Is(err, live.ErrNoApp) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv(runpool) == "" {
		t.Skip("set " + runpool + " to an image of Runpool that the engine has: this starts containers with every right there")
	}
	k := newClock(t)
	ctx, done := context.WithDeadline(t.Context(), k.at(served))
	defer done()
	c := newController(ctx, t, k, newGitHub(ctx, t, app))
	first, second := c.mark+"-first", c.mark+"-second"
	var long, other, fails *job

	k.step(t, "doctor has nothing against it", served, 0, func(ctx context.Context, t *testing.T) {
		c.configure(ctx, t, first, place.RepositoryB)
		c.doctor(ctx, t)
	})
	k.step(t, "it begins with nothing", served, 0, func(ctx context.Context, t *testing.T) { c.up(ctx, t) })
	k.step(t, "a job is cancelled beside one that goes on", served, 0, func(ctx context.Context, t *testing.T) {
		long = c.queue(ctx, t, place.RepositoryA, c.mark, place.Job{Name: "long", Works: true, Lasts: 2 * time.Minute})
		cancelled := c.queue(ctx, t, place.RepositoryB, c.mark, place.Job{Name: "cancelled", Lasts: 20 * time.Minute})
		c.begins(ctx, t, cancelled)
		c.must(ctx, t, c.place.Cancel(ctx, cancelled.run))
		c.ends(ctx, t, cancelled, "cancelled", 40*time.Second)
		c.begins(ctx, t, long)
		c.only(ctx, t, long) // so that no result has to come through what follows
	})
	k.step(t, "a job goes on through a kill", served, 35*time.Second, func(ctx context.Context, t *testing.T) {
		c.run(ctx, t, "docker compose kill")
		c.run(ctx, t, "docker wait "+c.id)
		c.up(ctx, t)
		c.goes(t, long)
	})
	k.step(t, "a job goes on through a stop and another file", served, 35*time.Second, func(ctx context.Context, t *testing.T) {
		c.stop(ctx, t)
		c.configure(ctx, t, second) // and repository B leaves it
		c.run(ctx, t, compose.Restart)
		c.serves(ctx, t)
		c.moved = time.Now()
		c.goes(t, long)
	})
	k.step(t, "a job comes by the new label", served, 55*time.Second, func(ctx context.Context, t *testing.T) {
		c.other(t)
		other = c.queue(ctx, t, place.RepositoryA, second, place.Job{Name: "other", Works: true, Container: inside})
		c.begins(ctx, t, other)
		// This one and the long one have all the room now, and nothing else keeps a third one waiting. No sleep takes
		// its time, so it fails.
		fails = c.queue(ctx, t, place.RepositoryA, second, place.Job{Name: "fails", Lasts: -time.Second})
		c.ends(ctx, t, other, "success", ending)
	})
	k.step(t, "a third job waited for room, and fails", served, 35*time.Second, func(ctx context.Context, t *testing.T) {
		if fails == nil {
			t.Skip(leftOut{"no third job was queued"})
		}
		c.ends(ctx, t, fails, "failure", ending)
		c.must(ctx, t, c.read(ctx, long))
		c.waited(t, fails, long, other)
	})
	k.step(t, "the long job ends well", served, 5*time.Second, func(ctx context.Context, t *testing.T) {
		c.ends(ctx, t, long, "success", 2*time.Minute)
	})
	k.step(t, "the status has each job as GitHub does", looked, 0, c.look)
	k.step(t, "the repository that left has no scale set", served, 10*time.Second, func(ctx context.Context, t *testing.T) {
		c.other(t)
		// The controller looks once a minute, and GitHub may refuse the first time.
		c.until(ctx, t, "GitHub has none there", time.Until(c.moved.Add(200*time.Second)).Round(time.Second), func(ctx context.Context) (bool, error) {
			left, err := c.sets(ctx, place.RepositoryB)
			return len(left) == 0, err
		})
	})
	k.step(t, "the instance stops and says how to remove it", stepped, 0, c.leaves)
	k.step(t, "Ctrl-C ends the removal in its middle", looked, 25*time.Second, c.cut)
	k.step(t, "the removal leaves nothing", stepped, 0, c.uninstall)
}

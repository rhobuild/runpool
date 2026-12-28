// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package jobs_test has a controller of Runpool serve jobs that GitHub sends, on this machine and
// in a container as an operator starts one. What it writes goes to a public log, so it tells no
// name of GitHub's and nothing that a runner says.
package jobs_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/summary"
)

const (
	// whole is the time for all the steps. What they made leaves after it, before the check ends.
	whole = 38 * time.Minute
	// inside is the image of a job that names a container: one with the certificates and the
	// curl that its steps use.
	inside = "docker.io/library/buildpack-deps:trixie-curl@sha256:0ef1f7985094f84de459839374fcab108f9d03dd4b324b68bdc6daf7a7905f4c"
)

// Each step goes on from where the one before it left the machine and GitHub.
func TestTheControllerServesTheJobsOfGitHub(t *testing.T) {
	at := newGitHub(t) // first, since it takes the key away from the programs that the other one starts
	ctx, end := context.WithTimeout(t.Context(), whole)
	defer end()
	c, first, second := newController(ctx, t, at), at.mark+"-first", at.mark+"-second"
	step := func(name string, does func(t *testing.T)) {
		if !t.Failed() {
			t.Run(name, does)
		}
	}
	step("it begins with nothing", func(t *testing.T) { c.serve(ctx, t, place.RepositoryA, first) })
	step("six jobs work, two at once", func(t *testing.T) {
		var jobs []place.Job
		for i := range 6 {
			jobs = append(jobs, place.Job{Name: fmt.Sprintf("job-%d", i+1), Works: true, Container: []string{"", inside}[i%2]})
		}
		records := c.ended(ctx, t, c.queue(ctx, t, first, jobs...), len(jobs))
		if !slices.ContainsFunc(records, func(r place.Record) bool {
			return slices.ContainsFunc(records, func(o place.Record) bool {
				return o.Name != r.Name && !o.Started.After(r.Started) && o.Ended.After(r.Started) // Two may start in one second.
			})
		}) {
			t.Error("no two of the jobs ran at once, and there is room for them")
		}
		c.empty(ctx, t)
	})
	step("somebody cancels a job", func(t *testing.T) {
		batch := c.queue(ctx, t, first, place.Job{Name: "cancelled", Lasts: 20 * time.Minute})
		c.busy(ctx, t)
		c.must(t, c.place.Cancel(ctx, batch))
		c.empty(ctx, t)
	})
	step("a job goes on through a stop and a kill", func(t *testing.T) {
		batch := c.queue(ctx, t, first, place.Job{Name: "long", Works: true, Lasts: 4 * time.Minute})
		c.busy(ctx, t)
		c.stop(ctx, t)
		c.serve(ctx, t, place.RepositoryA, first)
		killed := time.Now() // A job ends well after it only if its containers went on.
		c.run(ctx, t, "docker", "kill", c.id)
		c.run(ctx, t, "docker", "wait", c.id)
		c.run(ctx, t, "docker", "start", c.id)
		if long := c.ended(ctx, t, batch, 1)[0]; !long.Ended.After(killed) {
			t.Error("the job had ended before the controller was killed, so this says nothing of a kill")
		}
		c.empty(ctx, t)
	})
	step("the file has another label", func(t *testing.T) {
		c.stop(ctx, t)
		c.serve(ctx, t, place.RepositoryA, second)
		c.ended(ctx, t, c.queue(ctx, t, second, place.Job{Name: "other", Works: true}), 1)
		c.gone(ctx, t, first)
		c.empty(ctx, t)
	})
	// A file has to name a repository, so this one leaves it for another one.
	step("the repository leaves the file", func(t *testing.T) {
		c.stop(ctx, t)
		c.serve(ctx, t, place.RepositoryB, second)
		c.gone(ctx, t, c.mark)
		c.empty(ctx, t)
		c.stop(ctx, t)
	})
}

func (c *controller) queue(ctx context.Context, t *testing.T, label string, jobs ...place.Job) place.Batch {
	t.Helper()
	for i := range jobs {
		jobs[i].RunsOn.Labels = []string{label}
	}
	batch, err := c.place.Queue(ctx, place.RepositoryA, jobs...)
	c.must(t, err)
	return batch
}

// busy waits until a runner has said that it has a job.
func (c *controller) busy(ctx context.Context, t *testing.T) {
	t.Helper()
	c.until(ctx, t, "a runner has the job", 5*time.Minute, func(ctx context.Context) (bool, error) {
		now, err := c.state(ctx)
		return slices.ContainsFunc(now.Runners, func(r state.Runner) bool { return r.State == state.RunnerRegistered && !r.FirstBusyAt.IsZero() }), err
	})
}

// ended reads at GitHub how the jobs of a run ended: each one well, at its first attempt, and on a
// runner of this machine that no other had.
func (c *controller) ended(ctx context.Context, t *testing.T, batch place.Batch, many int) (records []place.Record) {
	t.Helper()
	c.until(ctx, t, "GitHub has seen each job end", 15*time.Minute, func(ctx context.Context) (_ bool, err error) {
		records, err = c.place.Jobs(ctx, batch)
		return len(records) == many && !slices.ContainsFunc(records, func(r place.Record) bool { return r.State != "completed" }), err
	})
	had := map[string]bool{}
	for _, r := range records {
		if r.Result != "success" || r.Attempt != 1 || had[r.Runner] || !strings.HasPrefix(r.Runner, c.mark+"-") {
			t.Errorf("%s ended as %q, at the attempt %d, on %q; want a success, at the first, on a runner of its own", r.Name, r.Result, r.Attempt, r.Runner)
		}
		had[r.Runner] = true
		summary.Tell(t, "%s waited %s and took %s", r.Name, r.Started.Sub(r.Queued), r.Ended.Sub(r.Started))
	}
	return records
}

// empty waits until no runner has a place, and the instance has here only the network that all
// its jobs share.
func (c *controller) empty(ctx context.Context, t *testing.T) {
	t.Helper()
	c.until(ctx, t, "nothing of a job is left here", 5*time.Minute, func(ctx context.Context) (bool, error) {
		now, err := c.state(ctx)
		if err != nil || slices.ContainsFunc(now.Runners, func(r state.Runner) bool { return r.State != state.RunnerRemoved }) {
			return false, err
		}
		left, err := c.engine.Owned(ctx, engine.Owner{Instance: now.Instance})
		return !slices.ContainsFunc(left, func(o engine.Object) bool { return o.Owner.Part != engine.PartUplink }), err
	})
}

// gone waits until GitHub has no scale set with a label at the repository of the jobs.
func (c *controller) gone(ctx context.Context, t *testing.T, label string) {
	t.Helper()
	c.until(ctx, t, "GitHub has no scale set that left the file", 10*time.Minute, func(ctx context.Context) (bool, error) {
		left, err := c.sets(ctx, place.RepositoryA, label)
		return len(left) == 0, err
	})
}

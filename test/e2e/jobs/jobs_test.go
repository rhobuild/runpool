// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package jobs_test runs jobs that GitHub sends, each in a capsule of Runpool on this
// machine. What it writes goes to a public log, so it tells no name of GitHub's and
// nothing that a runner says.
package jobs_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

const (
	// many is how many jobs this machine is sent, and atOnce how many of them it runs at
	// the same time. The machines of GitHub have the room of two.
	many, atOnce = 10, 2
	// soon is how long after its runner says that it has a job the controller may know it.
	soon = 2 * time.Second
	// whole is the time for all of it, and one that for a job from its order to its end.
	whole, one = 40 * time.Minute, 12 * time.Minute
)

// inside is the image of a job that names a container: one with the certificates and the
// curl that its steps use.
const inside = "docker.io/library/buildpack-deps:trixie-curl@sha256:0ef1f7985094f84de459839374fcab108f9d03dd4b324b68bdc6daf7a7905f4c"

// ran is what became of one job on this machine.
type ran struct {
	runner string
	state  engine.State
	err    error
	late   time.Duration // from the line of the runner to the word of its capsule
}

// Every job that GitHub gives to a scale set runs once in a capsule and ends well. Half of
// them run their steps in a container of their own. The controller hears that a job began
// without GitHub, whose own message comes with a later poll.
func TestTheJobsOfGitHubEndWell(t *testing.T) {
	at := newGitHub(t) // first, since it takes the key away from the programs that the other one starts
	m := newMachine(t)
	ctx, stop := context.WithTimeout(t.Context(), whole)
	defer stop()

	set, err := at.place.Set(ctx, place.RepositoryA, place.Set{Name: m.instance})
	at.must(t, err)
	client := at.client(t)
	session, err := client.OpenSession(ctx, set.ID, m.instance)
	at.must(t, err)
	t.Cleanup(func() {
		ctx, done := after(t)
		defer done()
		at.check(t, session.Close(ctx))
	})

	var jobs []place.Job
	for i := range many {
		job := place.Job{Name: fmt.Sprintf("job-%02d", i+1), RunsOn: place.RunsOn{Labels: []string{set.Name}}, Works: true}
		if i%2 == 1 {
			job.Container = inside
		}
		jobs = append(jobs, job)
	}
	batch, err := at.place.Queue(ctx, place.RepositoryA, jobs...)
	at.must(t, err)

	// It is a total. GitHub takes back a job that no runner has in five minutes, so it is
	// given room for no more than what runs, and gives the next one when a job ends.
	session.SetCapacity(atOnce)
	assigned := make(chan struct{}, many)
	polls, enough := context.WithCancel(ctx)
	ended := make(chan error, 1)
	go func() {
		err := listen(polls, session, assigned)
		if err != nil {
			stop() // no other job comes, and the lanes would wait for one
		}
		ended <- err
	}()

	results := make(chan ran, many)
	var all sync.WaitGroup
	for lane := range atOnce {
		all.Go(func() {
			for i := lane; i < many; i += atOnce {
				select {
				case <-assigned:
				case <-ctx.Done():
					return
				}
				runner := fmt.Sprintf("%s-%02d", m.instance, i+1)
				results <- m.job(ctx, t, runner, func(ctx context.Context, _ string) (secret.Text, error) {
					given, err := client.NewRunner(ctx, set.ID, runner, "_work")
					return given.Encoded, err
				}, func(err error) { at.check(t, err) })
			}
		})
	}
	all.Wait()
	enough()
	at.check(t, <-ended)
	close(results)

	runners := map[string]bool{}
	for r := range results {
		if r.err != nil {
			at.check(t, fmt.Errorf("%s: %w", r.runner, r.err))
			continue
		}
		if r.state.Code != 0 {
			t.Errorf("the capsule of %s ended with %+v", r.runner, r.state)
		}
		if r.late < -soon || r.late > soon {
			t.Errorf("the word of %s came %s after the line of its runner; want %s at the most", r.runner, r.late, soon)
		}
		tell(t, "%s: the word came %s after the line of the runner", r.runner, r.late.Round(time.Millisecond))
		runners[r.runner] = true
	}
	if len(runners) != many { // and GitHub would keep the others waiting
		t.Fatalf("%d of %d capsules ran to their end", len(runners), many)
	}
	at.ended(ctx, t, batch, jobs, runners)
}

// listen takes each message of a session and tells of each job that it gives, until its
// context ends.
func listen(ctx context.Context, session *githubactions.Session, assigned chan<- struct{}) error {
	told := 0
	for ctx.Err() == nil {
		message, err := session.Receive(ctx)
		if err != nil || message == nil {
			if ctx.Err() == nil && err != nil {
				return err
			}
			continue
		}
		if message.AcquireError != nil {
			return message.AcquireError
		}
		if err := session.Acknowledge(ctx, message.ID); err != nil && ctx.Err() == nil {
			return err
		}
		for range len(message.Assigned) + len(message.Acquired) {
			if told++; told > many {
				return fmt.Errorf("GitHub gave %d jobs, and %d were queued", told, many)
			}
			assigned <- struct{}{}
		}
	}
	return nil
}

// ended reads at GitHub how the jobs of a run ended: each one well, at its first attempt,
// and on a runner of this machine that no other had.
func (g *gitHub) ended(ctx context.Context, t *testing.T, batch place.Batch, jobs []place.Job, runners map[string]bool) {
	t.Helper()
	var records []place.Record
	for {
		var err error
		records, err = g.place.Jobs(ctx, batch)
		g.must(t, err)
		if len(records) == len(jobs) && !slices.ContainsFunc(records, func(r place.Record) bool { return r.State != "completed" }) {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("GitHub tells %d of %d jobs, and not each one has ended", len(records), len(jobs))
		case <-time.After(5 * time.Second):
		}
	}
	for _, r := range records {
		if !slices.ContainsFunc(jobs, func(j place.Job) bool { return j.Name == r.Name }) {
			t.Errorf("GitHub tells a job that nobody queued: %s", r.Name)
		}
		if r.Result != "success" || r.Attempt != 1 || !runners[r.Runner] {
			t.Errorf("%s ended as %q, at the attempt %d, on a runner of its own: %t", r.Name, r.Result, r.Attempt, runners[r.Runner])
		}
		delete(runners, r.Runner)
		tell(t, "%s, on %s: it waited %s and took %s", r.Name, r.Runner, r.Started.Sub(r.Queued), r.Ended.Sub(r.Started))
	}
}

// tell writes a figure in the log of its test and, on GitHub, in the page of its run. A
// test that passes shows no log.
func tell(t *testing.T, said string, of ...any) {
	t.Helper()
	said = fmt.Sprintf(said, of...)
	t.Log(said)
	page := os.Getenv("GITHUB_STEP_SUMMARY")
	if page == "" {
		return
	}
	to, err := os.OpenFile(page, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		t.Error(err)
		return
	}
	_, err = fmt.Fprintf(to, "- %s\n", said)
	if err := errors.Join(err, to.Close()); err != nil {
		t.Error(err)
	}
}

// line gives when a runner said that it has a job, by its log with the times of Docker.
func line(log string) (time.Time, error) {
	for each := range strings.Lines(log) {
		if when, said, ok := strings.Cut(each, " "); ok && strings.Contains(said, "Running job:") {
			return time.Parse(time.RFC3339Nano, when)
		}
	}
	return time.Time{}, fmt.Errorf("in %d lines the runner does not say that it has a job", strings.Count(log, "\n"))
}

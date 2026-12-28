// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/credential"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// set is a scale set, as the product has it.
type set struct {
	client       *githubactions.Client
	name         string
	githubID, id int64
}

func (s *stand) set(name string) set {
	s.Helper()
	client, err := githubactions.NewClient(githubactions.ClientConfig{ConfigURL: "https://github.com/" + repository,
		Credential: credential.Secret{Token: secret.Hide(simulator.Token)}, Transport: s})
	s.must(err)
	s.Cleanup(client.Close)
	made, err := client.EnsureScaleSet(s.Context(), "", name, 0, false, func() error { return nil })
	s.must(err)
	of := set{client: client, name: name, githubID: int64(made.ID)}
	s.must(s.store.Update(s.Context(), func(tx *state.Tx) error {
		row, err := tx.EnsureScaleSet(state.NewScaleSet{
			Target:      state.Target{Server: "github.com", Scope: address.Repository, GitHubID: 41, URL: "https://github.com/" + repository},
			RunnerGroup: state.RunnerGroup{GitHubID: 1}, Profile: name, Architecture: labels.X64})
		of.id = row.ID
		return err
	}))
	return of
}

// queue starts a job that GitHub gives to a set.
func (s *stand) queue(of set, lasts time.Duration) simulator.Run {
	s.Helper()
	session, err := of.client.OpenSession(s.Context(), int(of.githubID), "test")
	s.must(err)
	run := s.github.Queue(simulator.Job{Repository: repository, Labels: []string{of.name}, Lasts: lasts})
	message, err := session.Poll(s.Context(), 10)
	s.must(err)
	s.must(session.Handled(s.Context(), message.ID))
	s.must(session.Close(s.Context()))
	return run
}

// noted is the Book of the product, and keeps what was told of an end: the store shows a
// runner no more once it is over.
type noted struct {
	Book
	s *stand
}

func (n noted) MarkRunnerFinished(ctx context.Context, id int64, end runners.End) error {
	n.s.mu.Lock()
	n.s.ends[id] = end
	n.s.mu.Unlock()
	return n.Book.MarkRunnerFinished(ctx, id, end)
}

func (s *stand) end(id int64) runners.End {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ends[id]
}

// book and machine are what a controller has of the two.
func (s *stand) book() Book {
	return Book{Store: s.store.Store, Image: func(profile string) (runners.Image, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.image, profile != s.bare
	}}
}

func (s *stand) machine() Machine {
	return Machine{Maker: s.maker, Instance: "one", Job: func(_ context.Context, r runners.Runner) (capsule.Job, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.began[r.Name] = r.Image
		return s.job, nil
	}}
}

// controlled is a set that a controller leads, until stop or leave.
type controlled struct {
	*runners.Life
	s            *stand
	of           set
	late         time.Duration // from the row of a new runner until whoever wrote it goes on
	lasts        time.Duration // how long a runner has once it is registered
	ctx, writing context.Context
	end, kill    context.CancelFunc // of ctx, and of both
	many         sync.WaitGroup
}

// control begins a controller for a set, which goes on from what the store says.
func (s *stand) control(of set, hold *runners.Hold, lasts time.Duration) *controlled {
	s.Helper()
	var last runners.Standing
	s.must(s.store.View(s.Context(), func(v *state.View) error {
		all, err := v.ScaleSets()
		for _, one := range all {
			if one.ID == of.id {
				last = runners.Standing{Failures: one.ConsecutiveStartFailures, StartRetryAt: one.StartRetryAt}
			}
		}
		return err
	}))
	c := &controlled{s: s, of: of, lasts: lasts}
	github := s.asks(of)
	c.writing, c.kill = context.WithCancel(s.Context())
	c.ctx, c.end = context.WithCancel(c.writing)
	c.Life = runners.New(runners.Parts{
		Book:    noted{s.book(), s},
		Machine: s.machine(),
		GitHub:  func() (runners.GitHub, *runners.Hold) { return github, hold },
		Crew:    new(runners.Crew), ScaleSetID: of.id, Wake: func() {}, Log: s.log,
	}, last)
	return c
}

// write gives a runner its row, in the image that is in force.
func (s *stand) write(name string, purpose runners.Purpose, of set) (r runners.Runner, err error) {
	err = s.store.Update(s.Context(), func(tx *state.Tx) error {
		row, err := tx.AddRunner(state.NewRunner{Name: name, Purpose: state.Purpose(purpose), ScaleSetID: of.id,
			ImageReference: s.image.Reference, ImageDigest: s.image.Digest, Size: state.Resources{NanoCPUs: 1, MemoryBytes: 1}}, state.Resources{NanoCPUs: s.room, MemoryBytes: s.room})
		r = runnerOf(row)
		return err
	})
	return r, err
}

// start gives a runner its row and leads it, and says which row it is.
func (c *controlled) start(purpose runners.Purpose) (id int64) {
	c.s.Helper()
	c.s.last++
	name := fmt.Sprintf("runner-%d", c.s.last)
	r, err := c.Crew.Add(name, func() (runners.Runner, error) {
		r, err := c.s.write(name, purpose, c.of)
		time.Sleep(c.late) //nolint:forbidigo // in a bubble it moves the simulated clock, and waits for no machine
		return r, err
	})
	c.s.must(err)
	c.many.Go(func() { c.Start(c.ctx, c.writing, r, c.lasts) })
	return r.ID
}

// lead takes up a runner that another controller started.
func (c *controlled) lead(r state.Runner) {
	c.many.Go(func() { c.Lead(c.ctx, c.writing, runnerOf(r)) })
}

// keep has the controller look for whom nobody leads, in its set and in others that it has.
func (c *controlled) keep(others ...*controlled) {
	lives := map[int64]*runners.Life{c.of.id: c.Life}
	for _, other := range others {
		other.Crew, lives[other.of.id] = c.Crew, other.Life
	}
	k := runners.Keeper{Book: c.Book, Machine: c.Machine, Crew: c.Crew, Life: func(id int64) *runners.Life { return lives[id] },
		Passed: func(error) {}, Log: c.s.log}
	c.many.Go(func() { k.Keep(c.ctx, c.writing) })
}

// stop ends the controller as a kill does, and nothing else.
func (c *controlled) stop() {
	c.kill()
	c.many.Wait()
}

// leave ends it in order, and gives how long that took.
func (c *controlled) leave() time.Duration {
	began := time.Now()
	c.end()
	c.many.Wait()
	c.kill()
	return time.Since(began)
}

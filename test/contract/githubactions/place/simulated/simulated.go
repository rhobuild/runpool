// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package simulated is the simulated GitHub as a place, so that a question is
// asked of it with the very code that asks the real one.
package simulated

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

// Place is a place.Place. It belongs inside a bubble of testing/synctest, and
// leaves with it, so nothing in it has to be removed.
type Place struct {
	GitHub *simulator.GitHub
	// Via carries the calls. A test may put its own before it.
	Via http.RoundTripper

	mu   sync.Mutex
	runs map[int64][]simulator.Run // the simulator has one job in each run
}

var _ place.Place = (*Place)(nil)

const owner = "acme"

// New is a GitHub that behaves so, with nothing in it.
func New(t testing.TB, behavior simulator.Behavior) *Place {
	t.Helper()
	g := simulator.New(behavior)
	return &Place{GitHub: g, Via: g.Transport(t), runs: map[int64][]simulator.Run{}}
}

// name is the one of an address: OWNER, or OWNER/REPOSITORY.
func name(at place.Address) string {
	if at == place.Organization {
		return owner
	}
	return owner + "/" + strings.ReplaceAll(string(at), " ", "-")
}

// Client is a place.Place's.
func (p *Place) Client(at place.Address) (*scaleset.Client, error) {
	return scaleset.NewClientWithPersonalAccessToken(scaleset.NewClientWithPersonalAccessTokenConfig{
		GitHubConfigURL: "https://github.com/" + name(at), PersonalAccessToken: simulator.Token,
	}, scaleset.WithHTTPClient(&http.Client{Transport: p.Via}))
}

// Set is a place.Place's.
func (p *Place) Set(ctx context.Context, at place.Address, asked place.Set) (*scaleset.RunnerScaleSet, error) {
	client, err := p.Client(at)
	if err != nil {
		return nil, err
	}
	var labels []scaleset.Label
	for _, label := range asked.Labels {
		labels = append(labels, scaleset.Label{Name: label})
	}
	return client.CreateRunnerScaleSet(ctx, &scaleset.RunnerScaleSet{Name: asked.Name, RunnerGroupID: max(asked.Group, 1),
		Labels: labels, RunnerSetting: scaleset.RunnerSetting{DisableUpdate: true}})
}

// Queue is a place.Place's.
func (p *Place) Queue(_ context.Context, in place.Address, jobs ...place.Job) (place.Batch, error) {
	if len(jobs) == 0 {
		return place.Batch{}, errors.New("a run has a job at least")
	}
	var runs []simulator.Run
	for _, job := range jobs {
		runs = append(runs, p.GitHub.Queue(simulator.Job{Repository: name(in), Labels: job.RunsOn.Labels, Lasts: job.Lasts}))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	batch := place.Batch{Run: int64(runs[0]), In: in}
	p.runs[batch.Run] = runs
	return batch, nil
}

// Cancel is a place.Place's.
func (p *Place) Cancel(_ context.Context, batch place.Batch) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, run := range p.runs[batch.Run] {
		p.GitHub.Cancel(run)
	}
	return nil
}

// Group is a place.Place's. No question asks it of a simulated GitHub yet, nor the
// two that follow.
func (p *Place) Group(context.Context, string, ...place.Address) (place.Group, error) {
	return place.Group{}, unasked("a group of runners")
}

// Jobs is a place.Place's.
func (p *Place) Jobs(context.Context, place.Batch) ([]place.Record, error) {
	return nil, unasked("the jobs of a run")
}

// Listed is a place.Place's.
func (p *Place) Listed(context.Context, place.Address, int) (place.Listing, error) {
	return place.Listing{}, unasked("how a runner stands")
}

func unasked(what string) error { return fmt.Errorf("the simulated GitHub does not tell %s yet", what) }

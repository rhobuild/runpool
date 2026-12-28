// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package simulated is the simulated GitHub as a place, so that a question is
// asked of it with the very code that asks the real one.
package simulated

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// Place is a place.Place. It belongs inside a bubble of testing/synctest, and
// leaves with it, so nothing in it has to be removed.
type Place struct {
	GitHub *simulator.GitHub
	// Via carries the calls. A test may put its own before it.
	Via http.RoundTripper

	mu   sync.Mutex
	runs map[int64][]queued // the jobs of each run
}

// queued is a job by its name, and the number by which the simulator knows it.
type queued struct {
	name   string
	number simulator.Run
}

var _ place.Place = (*Place)(nil)

const (
	owner = "acme"
	// theDefault is the number of the group that every address has.
	theDefault = 1
)

// New is a GitHub that behaves so, with nothing in it.
func New(t testing.TB, behavior simulator.Behavior) *Place {
	t.Helper()
	g := simulator.New(behavior)
	return &Place{GitHub: g, Via: g.Transport(t), runs: map[int64][]queued{}}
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
	made, err := client.CreateRunnerScaleSet(ctx, &scaleset.RunnerScaleSet{Name: asked.Name, RunnerGroupID: max(asked.Group, theDefault),
		Labels: labels, RunnerSetting: scaleset.RunnerSetting{DisableUpdate: true}})
	return made, place.Refused(err)
}

// Sets is a place.Place's.
func (p *Place) Sets(ctx context.Context, at place.Address) ([]scaleset.RunnerScaleSet, error) {
	client, err := p.Client(at)
	if err != nil {
		return nil, err
	}
	groups := []int64{theDefault}
	if at == place.Organization {
		if groups, err = rest.New(rest.Fixed(simulator.Token), &http.Client{Transport: p.Via}).Groups(ctx, owner); err != nil {
			return nil, err
		}
	}
	var all []scaleset.RunnerScaleSet
	for _, group := range groups {
		there, err := client.ListRunnerScaleSets(ctx, int(group))
		if err != nil {
			return nil, err
		}
		all = append(all, there...)
	}
	return all, nil
}

// Queue is a place.Place's.
func (p *Place) Queue(_ context.Context, in place.Address, jobs ...place.Job) (place.Batch, error) {
	if len(jobs) == 0 {
		return place.Batch{}, errors.New("a run has a job at least")
	}
	var run simulator.Run // that of the first job, and the others belong to it
	var all []queued
	for _, job := range jobs {
		number := p.GitHub.Queue(simulator.Job{Repository: name(in), Of: run, Name: job.Name,
			Labels: job.RunsOn.Labels, Group: job.RunsOn.Group, Lasts: job.Lasts})
		run, all = cmp.Or(run, number), append(all, queued{job.Name, number})
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.runs[int64(run)] = all
	return place.Batch{Run: int64(run), In: in}, nil
}

// Cancel is a place.Place's.
func (p *Place) Cancel(_ context.Context, batch place.Batch) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, job := range p.runs[batch.Run] {
		p.GitHub.Cancel(job.number)
	}
	return nil
}

// results are the words of the REST API for those of the simulator, which are the ones of
// the messages.
var results = map[string]string{simulator.Succeeded: "success", simulator.Failed: "failure", simulator.Canceled: "cancelled"}

// Jobs is a place.Place's.
func (p *Place) Jobs(_ context.Context, of place.Batch) ([]place.Record, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var records []place.Record
	for _, job := range p.runs[of.Run] {
		now := p.GitHub.Job(job.number)
		record := place.Record{Name: job.name, State: "queued", Result: results[now.Result], Runner: now.Runner, Attempt: 1,
			Queued: now.Queued, Started: now.Started, Ended: now.Ended}
		switch {
		case !now.Ended.IsZero():
			record.State = "completed"
		case !now.Started.IsZero():
			record.State = "in_progress"
		}
		records = append(records, record)
	}
	return records, nil
}

// Group is a place.Place's.
func (p *Place) Group(ctx context.Context, called string, repositories ...place.Address) (place.Group, error) {
	client, err := p.Client(place.Organization)
	if err != nil {
		return place.Group{}, err
	}
	admits := simulator.RunnerGroup{Name: called}
	for _, at := range repositories {
		admits.Repositories = append(admits.Repositories, name(at))
	}
	p.GitHub.Group(owner, admits)
	made, err := client.GetRunnerGroupByName(ctx, called)
	if err != nil {
		return place.Group{}, err
	}
	return place.Group{Name: made.Name, Number: made.ID, Repositories: repositories}, nil
}

// Runner is a place.Place's.
func (p *Place) Runner(ctx context.Context, at place.Address, set int, name string) (*scaleset.RunnerReference, error) {
	client, err := p.Client(at)
	if err != nil {
		return nil, err
	}
	if _, err := client.GenerateJitRunnerConfig(ctx, &scaleset.RunnerScaleSetJitRunnerSetting{Name: name, WorkFolder: "_work"}, set); err != nil {
		return nil, place.Refused(err)
	}
	return client.GetRunnerByName(ctx, name)
}

// Listed is a place.Place's. No question asks it of a simulated GitHub yet.
func (p *Place) Listed(context.Context, place.Address, int) (place.Listing, error) {
	return place.Listing{}, errors.New("the simulated GitHub does not tell how a runner stands yet")
}

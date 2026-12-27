// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package live

import (
	"context"
	"crypto/rand"
	_ "embed" // for what is installed
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// file is the name of the workflow in each repository, and workflow is what it
// has to be.
const file = "jobs.yml"

//go:embed jobs.yml
var workflow []byte

// action is the one in Docker that the workflow runs.
//
//go:embed action.yml
var action []byte

// installed is what each repository has to have, by its path there.
var installed = []struct {
	path string
	text []byte
}{{".github/workflows/" + file, workflow}, {".github/actions/look/action.yml", action}}

// job is one of those that the workflow is given.
type job struct {
	Name   string   `json:"name"`
	Group  string   `json:"group,omitempty"`
	Labels []string `json:"labels"`
	Lasts  float64  `json:"lasts"` // in seconds
}

// whole is a job that works. The workflow has no group for these.
type whole struct {
	job
	Container *container `json:"container"` // null when the job has none
}

type container struct {
	Image string `json:"image"`
}

// Queue is a place.Place's.
func (p *Place) Queue(ctx context.Context, in place.Address, jobs ...place.Job) (place.Batch, error) {
	alone, grouped, working := []job{}, []job{}, []whole{}
	for _, one := range jobs {
		asked := job{Name: one.Name, Group: one.RunsOn.Group, Labels: one.RunsOn.Labels, Lasts: one.Lasts.Seconds()}
		switch {
		case one.Works && asked.Group != "", !one.Works && one.Container != "":
			return place.Batch{}, fmt.Errorf("the workflow has no job such as %s: one that works names no group, and only that one has a container", one.Name)
		case one.Works && one.Container != "":
			working = append(working, whole{asked, &container{one.Container}})
		case one.Works:
			working = append(working, whole{asked, nil})
		case asked.Group != "":
			grouped = append(grouped, asked)
		default:
			alone = append(alone, asked)
		}
	}
	inputs := map[string]string{"correlation_id": rand.Text()}
	for name, list := range map[string]any{"jobs": alone, "grouped": grouped, "whole": working} {
		text, err := json.Marshal(list)
		if err != nil {
			return place.Batch{}, err
		}
		inputs[name] = string(text)
	}
	batch := place.Batch{In: in}
	err := p.pace.ask(ctx, func() (err error) {
		batch.Run, err = p.github.Dispatch(ctx, p.repository(in), file, inputs)
		if err == nil {
			return nil
		}
		// Only a refusal says that there is no run. An error of GitHub's own, or
		// an answer that never came, says nothing of it.
		if refusal, ok := errors.AsType[*rest.StatusError](err); ok && refusal.Status < http.StatusInternalServerError {
			return err
		}
		return fmt.Errorf("a run with the title \"jobs %s\" may be in the queue, and nothing here cancels it: %w", inputs["correlation_id"], err)
	})
	if err != nil {
		return place.Batch{}, err
	}
	p.mu.Lock()
	p.left[batch.Run] = len(jobs)
	p.mu.Unlock()
	p.owe(aRun, func(ctx context.Context) error {
		if p.ended(batch) {
			return nil
		}
		return p.Cancel(ctx, batch)
	})
	return batch, p.made(ctx, batch, len(jobs))
}

// makes is how long GitHub has to make the jobs of a run.
const makes = 2 * time.Minute

// made waits until GitHub has made every job of a run. A run that GitHub does not let
// start ends with none, and whoever waits for its jobs would never know.
func (p *Place) made(ctx context.Context, batch place.Batch, jobs int) error {
	ctx, late := context.WithTimeoutCause(ctx, makes, fmt.Errorf("GitHub did not make the %d jobs of a run in %s", jobs, makes))
	defer late()
	var refused error // why GitHub told nothing the last time that it was asked
	for {
		var run rest.Run
		records, err := p.Jobs(ctx, batch)
		if err == nil && len(records) >= jobs {
			return nil
		}
		if err == nil {
			err = p.pace.ask(ctx, func() (err error) { run, err = p.github.Run(ctx, p.repository(batch.In), batch.Run); return err })
		}
		if err == nil && run.Status == "completed" {
			// It may have made them and ended them since they were read.
			if records, err = p.Jobs(ctx, batch); err == nil && len(records) < jobs {
				return fmt.Errorf("GitHub ended a run as %q with %d of its %d jobs, and the page of the run says why", run.Conclusion, len(records), jobs)
			}
		}
		if ctx.Err() != nil {
			return errors.Join(context.Cause(ctx), refused)
		}
		refused = err
	}
}

// ended says whether every job of a run was seen to end, or the run was cancelled.
func (p *Place) ended(batch place.Batch) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.left[batch.Run] == 0
}

// Jobs is a place.Place's.
func (p *Place) Jobs(ctx context.Context, of place.Batch) ([]place.Record, error) {
	var all []rest.Job
	err := p.pace.ask(ctx, func() (err error) { all, err = p.github.Jobs(ctx, p.repository(of.In), of.Run); return err })
	if err != nil {
		return nil, err
	}
	var records []place.Record
	running := false
	for _, one := range all {
		if one.Conclusion == "skipped" {
			continue // a part of the workflow that was given no job
		}
		record := place.Record{Name: one.Name, State: one.Status, Result: one.Conclusion, Runner: one.Runner,
			Attempt: one.Attempt, Queued: one.Created, Ended: one.Completed}
		if one.Runner != "" { // GitHub gives a start to a job that waits too
			record.Started = one.Started
		}
		running = running || one.Status != "completed"
		records = append(records, record)
	}
	if !running {
		p.mu.Lock()
		defer p.mu.Unlock()
		if len(records) >= p.left[of.Run] { // Queue reads them before GitHub has made them all
			p.left[of.Run] = 0
		}
	}
	return records, nil
}

// Cancel is a place.Place's. What GitHub accepted once is not asked again: with a
// turn for each run, Clear would have no time left for the sets.
func (p *Place) Cancel(ctx context.Context, batch place.Batch) error {
	err := p.pace.ask(ctx, func() error { return p.github.Cancel(ctx, p.repository(batch.In), batch.Run) })
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.left[batch.Run] = 0
	return nil
}

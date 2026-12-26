// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package live

import (
	"context"
	"crypto/rand"
	_ "embed" // for the workflow
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// file is the name of the workflow in each repository, and workflow is what it
// has to be.
const file = "jobs.yml"

//go:embed jobs.yml
var workflow []byte

// job is one of those that the workflow is given.
type job struct {
	Name   string   `json:"name"`
	Group  string   `json:"group,omitempty"`
	Labels []string `json:"labels"`
	Lasts  float64  `json:"lasts"` // in seconds
}

// Queue is a place.Place's.
func (p *Place) Queue(ctx context.Context, in place.Address, jobs ...place.Job) (place.Batch, error) {
	alone, grouped := []job{}, []job{}
	for _, one := range jobs {
		asked := job{Name: one.Name, Group: one.RunsOn.Group, Labels: one.RunsOn.Labels, Lasts: one.Lasts.Seconds()}
		if asked.Group == "" {
			alone = append(alone, asked)
		} else {
			grouped = append(grouped, asked)
		}
	}
	inputs := map[string]string{"correlation_id": rand.Text()}
	for name, list := range map[string][]job{"jobs": alone, "grouped": grouped} {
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
	return batch, nil
}

// ended says whether every job of a run was seen to end.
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
		if len(records) >= p.left[of.Run] { // GitHub may not have made them all yet
			p.left[of.Run] = 0
		}
	}
	return records, nil
}

// Cancel is a place.Place's.
func (p *Place) Cancel(ctx context.Context, batch place.Batch) error {
	return p.pace.ask(ctx, func() error { return p.github.Cancel(ctx, p.repository(batch.In), batch.Run) })
}

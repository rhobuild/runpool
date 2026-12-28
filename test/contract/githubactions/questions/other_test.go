// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions_test

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/simulated"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/questions"
)

// other is a GitHub that a test makes do otherwise with the jobs and the groups that it is
// given, and that counts what a question leaves behind.
type other struct {
	*simulated.Place
	t *testing.T
	// takes gives the jobs that GitHub makes for one that was queued.
	takes func(place.Job) []place.Job
	// serves is what a new group says that it serves, when it is not what was asked.
	serves func([]place.Address) []place.Address
	// tells changes what is read of the jobs of a run.
	tells func([]place.Record) ([]place.Record, error)
	// begins is how long GitHub takes to make the jobs of a run, lasts how long after that
	// it tells so, and made is called then.
	begins, lasts time.Duration
	made          func(place.Batch, []place.Job)
	// puts is the group in which a set is made, when it is not the one that was asked, and
	// makes how long that takes.
	puts  func(int) int
	makes time.Duration
	// cancels is why GitHub does not cancel a run.
	cancels error

	mu      sync.Mutex
	sets    []place.Set // in the order in which they were made
	asked   []place.Job
	last    time.Time      // when the last run was queued
	waiting map[int64]bool // the runs that nobody cancelled
	clients int            // how many were asked for
}

func otherwise(change func(*other)) func(*testing.T) place.Place {
	return func(t *testing.T) place.Place { return doing(t, simulator.Measured(), change) }
}

func doing(t *testing.T, behavior simulator.Behavior, change func(*other)) *other {
	o := &other{Place: simulated.New(t, behavior), t: t, waiting: map[int64]bool{}}
	change(o)
	return o
}

func (o *other) Client(at place.Address) (*scaleset.Client, error) {
	o.mu.Lock()
	o.clients++
	o.mu.Unlock()
	return o.Place.Client(at)
}

func (o *other) Set(ctx context.Context, at place.Address, asked place.Set) (*scaleset.RunnerScaleSet, error) {
	<-time.After(o.makes)
	o.mu.Lock()
	o.sets = append(o.sets, asked)
	o.mu.Unlock()
	if o.puts != nil {
		asked.Group = o.puts(asked.Group)
	}
	return o.Place.Set(ctx, at, asked)
}

func (o *other) Group(ctx context.Context, name string, repositories ...place.Address) (place.Group, error) {
	made, err := o.Place.Group(ctx, name, repositories...)
	if o.serves != nil {
		made.Repositories = o.serves(made.Repositories)
	}
	return made, err
}

func (o *other) Queue(ctx context.Context, in place.Address, jobs ...place.Job) (place.Batch, error) {
	<-time.After(o.begins)
	var made []place.Job
	for _, job := range jobs {
		if o.takes == nil {
			made = append(made, job)
		} else {
			made = append(made, o.takes(job)...)
		}
	}
	batch, err := o.Place.Queue(ctx, in, made...)
	<-time.After(o.lasts)
	if o.made != nil {
		o.made(batch, jobs)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.asked, o.last = append(o.asked, jobs...), time.Now()
	o.waiting[batch.Run] = true
	return batch, err
}

func (o *other) Cancel(ctx context.Context, batch place.Batch) error {
	if o.cancels != nil {
		return o.cancels
	}
	o.mu.Lock()
	delete(o.waiting, batch.Run)
	o.mu.Unlock()
	return o.Place.Cancel(ctx, batch)
}

func (o *other) Jobs(ctx context.Context, of place.Batch) ([]place.Record, error) {
	records, err := o.Place.Jobs(ctx, of)
	if o.tells == nil || err != nil {
		return records, err
	}
	return o.tells(records)
}

// opened is how many sessions nobody has asked to close.
func (o *other) opened() int {
	sessions := 0
	for _, call := range o.GitHub.Calls() {
		if call.Route == simulator.Open {
			sessions++
		}
		if call.Route == simulator.Close {
			sessions--
		}
	}
	return sessions
}

// TestAQuestionLeavesNothingToRun: it cancels its jobs and closes its sessions by itself,
// with an answer and with none. The sets are removed by whoever made the place.
func TestAQuestionLeavesNothingToRun(t *testing.T) {
	for _, q := range questions.All {
		for name, fails := range map[string]func(*other){
			"with an answer": func(*other) {},
			"with polls refused while its jobs are made": func(o *other) {
				o.takes = func(job place.Job) []place.Job {
					o.GitHub.Break(simulator.Poll, simulator.Always(http.StatusNotImplemented))
					return []place.Job{job}
				}
				o.lasts = time.Second
			},
			"with polls refused after that": func(o *other) {
				o.made = func(place.Batch, []place.Job) {
					o.GitHub.Break(simulator.Poll, simulator.Always(http.StatusNotImplemented))
				}
			},
		} {
			t.Run(q.Name+" "+name, func(t *testing.T) {
				var at *other
				if _, err := ask(t, q.Name, 1, func(t *testing.T) place.Place {
					at = doing(t, simulator.Measured(), fails)
					return at
				}); err != nil {
					t.Log(err)
				}
				if len(at.asked) == 0 || len(at.waiting) != 0 || at.opened() != 0 {
					t.Errorf("it queued %d jobs, and left %d runs and %d sessions", len(at.asked), len(at.waiting), at.opened())
				}
			})
		}
	}
}

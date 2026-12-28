// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package place says what a question about GitHub needs of it. The real GitHub
// is one place and a simulated one can be another, so that both are asked the
// same question and have to give the same answer.
package place

import (
	"context"
	"time"

	"github.com/actions/scaleset"
)

// Address is where runners and jobs are. It tells what the thing is and never
// its name, so it can be written in a public log.
type Address string

// The addresses of every place: one organization, and three repositories of it.
const (
	Organization Address = "organization"
	RepositoryA  Address = "repository a"
	RepositoryB  Address = "repository b"
	RepositoryC  Address = "repository c"
)

// Place is a GitHub that a question is asked of. What a question makes here is
// removed by whoever made the place.
type Place interface {
	// Client is a new one at each call, as another machine would have.
	Client(at Address) (*scaleset.Client, error)
	// Set makes a scale set. A question makes one in no other way, or its
	// runners would update themselves first and every time would be wrong.
	Set(ctx context.Context, at Address, asked Set) (*scaleset.RunnerScaleSet, error)
	// Sets lists every scale set of an address, whoever made it.
	Sets(ctx context.Context, at Address) ([]scaleset.RunnerScaleSet, error)
	// Group makes a group of runners of the organization, for these
	// repositories alone.
	Group(ctx context.Context, name string, repositories ...Address) (Group, error)
	// Runner registers a runner that nobody starts, and gives it as GitHub lists it by
	// that name, or nil when it lists none. What would start it is a credential, and
	// stays here.
	Runner(ctx context.Context, at Address, set int, name string) (*scaleset.RunnerReference, error)
	// Queue starts one run with these jobs, and comes back once GitHub has made
	// them. A run that may have been started all the same is told in the error,
	// and is never asked for again.
	Queue(ctx context.Context, in Address, jobs ...Job) (Batch, error)
	// Jobs reads how the jobs of a run stand.
	Jobs(ctx context.Context, of Batch) ([]Record, error)
	// Cancel ends a run. It is no error that it had ended by itself.
	Cancel(ctx context.Context, batch Batch) error
	// Listed reads how GitHub says that a runner stands.
	Listed(ctx context.Context, at Address, runner int) (Listing, error)
}

// Set is a scale set to make. With no group it is in the default one, and with
// no label its one label is its name.
type Set struct {
	Name   string
	Labels []string
	Group  int
}

// Group is a group of runners, with the repositories that GitHub says that it
// serves.
type Group struct {
	Name         string
	Number       int
	Repositories []Address
}

// Job is a job to queue. It waits as long as it says, and before that it may work.
type Job struct {
	Name   string
	RunsOn RunsOn
	Lasts  time.Duration
	// Works says that it does what a workflow asks of a runner: a service, a
	// checkout, an action in Docker, a build, a tool, the cache and a file that is
	// kept.
	Works bool
	// Container is the image that the steps of a job that works run in. With
	// none they run in the runner, and only these build an image.
	Container string
}

// RunsOn is what a job asks of its runner: every one of the labels, of which it
// has to name one at least, and the group when it names it.
type RunsOn struct {
	Labels []string
	Group  string
}

// Batch is the jobs that were queued together, known by the number of their
// run.
type Batch struct {
	Run int64
	In  Address
}

// Record is how a job stands. Its times are GitHub's own, in whole seconds, so
// none of them judges a limit of seconds.
type Record struct {
	Name    string
	State   string // as GitHub names it, such as queued, in_progress or completed
	Result  string // empty until the job ends
	Runner  string // empty until one has it
	Attempt int
	Queued  time.Time
	Started time.Time // zero until a runner has it
	Ended   time.Time // zero until it ends
}

// Listing is how GitHub says that a runner stands. A runner that is gone is
// listed no more.
type Listing struct{ Online, Busy, Gone bool }

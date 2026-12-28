// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/githubactions/simulator"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/simulated"
)

// What a GitHub may do otherwise with the jobs of a run, one way in each.

// runsOn has GitHub read other words, or another group, in the runs-on of a job.
func runsOn(reads func(place.RunsOn) place.RunsOn) func(*other) {
	return func(o *other) {
		o.takes = func(job place.Job) []place.Job {
			job.RunsOn = reads(job.RunsOn)
			return []place.Job{job}
		}
	}
}

// goesByName has a job reach a set by the name of the set.
func goesByName(o *other) {
	runsOn(func(asks place.RunsOn) place.RunsOn {
		o.mu.Lock()
		defer o.mu.Unlock()
		for _, set := range o.sets {
			if set.Name == asks.Labels[0] {
				asks.Labels = set.Labels
				break
			}
		}
		return asks
	})(o)
}

// goesByTheAge has a job reach the set that was made first of those that hold its labels,
// whatever address it is of.
func goesByTheAge(o *other) {
	runsOn(func(asks place.RunsOn) place.RunsOn {
		o.mu.Lock()
		defer o.mu.Unlock()
		for _, set := range o.sets {
			if (labels.Set{Labels: set.Labels}).Holds(asks.Labels) {
				asks.Labels = set.Labels
				break
			}
		}
		return asks
	})(o)
}

// goesByTheFirst has a job reach a set that holds the first of its labels.
var goesByTheFirst = runsOn(func(asks place.RunsOn) place.RunsOn {
	asks.Labels = asks.Labels[:1]
	return asks
})

func twice(o *other) {
	o.takes = func(job place.Job) []place.Job { return []place.Job{job, job} }
}

func called(name string) func(*other) {
	return func(o *other) {
		o.takes = func(job place.Job) []place.Job {
			job.Name = name
			return []place.Job{job}
		}
	}
}

func withoutSelfHosted(asks place.RunsOn) place.RunsOn {
	asks.Labels = slices.DeleteFunc(slices.Clone(asks.Labels), func(label string) bool { return label == "self-hosted" })
	return asks
}

func withoutGroup(asks place.RunsOn) place.RunsOn {
	asks.Group = ""
	return asks
}

// lowerAlone has a label in capitals be another word than the one of a set.
func lowerAlone(asks place.RunsOn) place.RunsOn {
	for _, label := range asks.Labels {
		if label != strings.ToLower(label) {
			return nobodys
		}
	}
	return asks
}

// goesByTheOrder has a job reach a set only with its labels in the order of the set.
func goesByTheOrder(o *other) {
	runsOn(func(asks place.RunsOn) place.RunsOn {
		o.mu.Lock()
		defer o.mu.Unlock()
		for _, set := range o.sets {
			next := 0
			for _, label := range set.Labels {
				if next < len(asks.Labels) && strings.EqualFold(label, asks.Labels[next]) {
					next++
				}
			}
			if next == len(asks.Labels) {
				return asks
			}
		}
		return nobodys
	})(o)
}

// again has the first job of a run given once more, under another number, some time after it.
func again(after time.Duration) func(*other) {
	return func(o *other) {
		o.made = func(batch place.Batch, jobs []place.Job) {
			time.AfterFunc(after, func() { o.GitHub.Queue(jobOf(batch, jobs[0])) })
		}
	}
}

// secondLater has GitHub queue the second job of a run some time after the first one.
func secondLater(after time.Duration) func(*other) {
	return func(o *other) {
		o.takes = func(job place.Job) []place.Job {
			if job.Name == "job 2" {
				job.RunsOn = nobodys
			}
			return []place.Job{job}
		}
		o.made = func(batch place.Batch, jobs []place.Job) {
			time.AfterFunc(after, func() { o.GitHub.Queue(jobOf(batch, jobs[1])) })
		}
	}
}

// ofAnotherRun has a run of somebody else ask for the same words with a job of the same name.
func ofAnotherRun(o *other) {
	o.made = func(_ place.Batch, jobs []place.Job) { o.GitHub.Queue(jobOf(place.Batch{}, jobs[0])) }
}

// endsTheRun has somebody cancel each run some time after its jobs were made.
func endsTheRun(after time.Duration) func(*other) {
	return func(o *other) {
		o.made = func(batch place.Batch, _ []place.Job) {
			time.AfterFunc(after, func() {
				if err := o.Place.Cancel(o.t.Context(), batch); err != nil {
					o.t.Error(err)
				}
			})
		}
	}
}

// records has GitHub show each job of a run so.
func records(shows place.Record) func(*other) {
	return func(o *other) {
		o.tells = func(all []place.Record) ([]place.Record, error) {
			for i := range all {
				all[i].State, all[i].Runner = shows.State, shows.Runner
			}
			return all, nil
		}
	}
}

// allGoToTheFirst has GitHub give every job to the set of the first one, and that one to
// nobody.
func allGoToTheFirst(o *other) {
	var first place.RunsOn
	o.takes = func(job place.Job) []place.Job {
		if job.Name == "job 1" {
			first, job.RunsOn = job.RunsOn, nobodys
		} else {
			job.RunsOn = first
		}
		return []place.Job{job}
	}
}

// swaps has GitHub give each of the two jobs of a run to the set of the other.
func swaps(o *other) {
	runsOn(func(place.RunsOn) place.RunsOn { return nobodys })(o)
	o.made = func(batch place.Batch, jobs []place.Job) {
		for i, job := range jobs {
			job.RunsOn = jobs[1-i].RunsOn
			o.GitHub.Queue(jobOf(batch, job))
		}
	}
}

// losesTheLabelOfAPoll has a job reach nobody when a set of the name that it asks for has
// polled.
func losesTheLabelOfAPoll(o *other) {
	runsOn(func(asks place.RunsOn) place.RunsOn {
		if slices.ContainsFunc(o.GitHub.Calls(), func(c simulator.Call) bool { return c.Route == simulator.Poll && c.Set == asks.Labels[0] }) {
			return nobodys
		}
		return asks
	})(o)
}

// unserved is a GitHub whose organization keeps the runners of its default group from the
// repository of the jobs.
func unserved(t *testing.T) place.Place {
	at := simulated.New(t, simulator.Measured())
	at.GitHub.Group("acme", simulator.RunnerGroup{Name: "Default", Repositories: []string{"acme/repository-b"}})
	return at
}

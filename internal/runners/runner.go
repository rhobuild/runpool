// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package runners decides how many runners a scale set needs and which ones it
// has too many of, and leads each one from its row to its end. It counts them
// against the number of jobs that GitHub assigned, and pairs no runner with a job,
// since GitHub gives any job to any idle runner of the set.
//
// What decides reads no clock, no store and no engine: the same state has the same
// answer. Pool, Life and Keeper have a clock, and ask the others by the interfaces of
// parts.go.
package runners

import "time"

// State is how far a runner is in its life. It only moves forward.
type State string

const (
	// Creating is a runner whose containers are being made.
	Creating State = "creating"
	// Provisioned is one that waits for the credential that lets it take a job.
	Provisioned State = "provisioned"
	// Registered is one that may take a job at any moment, or has it.
	Registered State = "registered"
	// Finished is one that runs no more, and of which the machine may still have something.
	Finished State = "finished"
	// Removed is one of which the machine has nothing left.
	Removed State = "removed"
)

// Purpose is what a runner was started for.
type Purpose string

const (
	// Job is a runner that takes one job of its scale set.
	Job Purpose = "job"
	// Probe is one that only shows whether a runner starts, or that tries something of the
	// machine for a Trial. It is never registered.
	Probe Purpose = "probe"
)

// Image names what a runner begins in, as its row has it to its end. Nothing here decides by it.
type Image struct{ Reference, Digest, RunnerVersion string }

// Runner is one runner of a scale set, or of none, as it was last written down.
type Runner struct {
	// ID is that of its row. Among those that are there, the newest has the
	// highest.
	ID int64
	// Name is the one that it has at GitHub and on the machine. No other has it.
	Name       string
	ScaleSetID int64 // the row of its scale set, or zero when it is of none
	Profile    string
	Image      Image
	Size       Resources
	Purpose    Purpose
	State      State
	// GitHubID is zero until GitHub gave one.
	GitHubID int64
	// RegisteredAt, FirstBusyAt and FinishedAt are when it was registered, when it
	// first said that it has a job and when it finished. Each is zero until then.
	RegisteredAt, FirstBusyAt, FinishedAt time.Time
	// StopDueAt is when it is stopped, whatever its job does.
	StopDueAt time.Time
	// AbsentAtGitHubSince is since when GitHub is known to have no such runner.
	AbsentAtGitHubSince time.Time
	// AbsentFromAssignedJobsSince is since when the assigned jobs of its set, which
	// GitHub counts, are known to have none of it. For one that cannot have had a job
	// that is its finish. One that has not finished goes on though GitHub completed its
	// job.
	AbsentFromAssignedJobsSince time.Time
}

// StopsAt is when a registered runner is stopped, whatever it does then.
func (r Runner) StopsAt() time.Time {
	at, _ := r.stops(r.AbsentFromAssignedJobsSince)
	return at
}

// stops says when a runner is stopped whose job GitHub completed at a moment, or never, and why.
func (r Runner) stops(completedAt time.Time) (at time.Time, reason string) {
	if at = completedAt.Add(outlives); !completedAt.IsZero() && at.Before(r.StopDueAt) {
		return at, JobCompleted
	}
	return r.StopDueAt, JobTimeout
}

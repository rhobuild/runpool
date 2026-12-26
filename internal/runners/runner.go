// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package runners decides how many runners a scale set needs and which ones it
// has too many of. It counts them against the number of jobs that GitHub
// assigned, and pairs no runner with a job, since GitHub gives any job to any
// idle runner of the set.
//
// It reads no clock, no store and no engine: the same state has the same answer.
package runners

import "time"

// State is how far a runner is in its life. It only moves forward.
type State string

const (
	// Creating is a runner whose containers are being made.
	Creating State = "creating"
	// Ready is one that waits for the order that lets it take a job.
	Ready State = "ready"
	// Ordered is one that may take a job at any moment, or has it.
	Ordered State = "ordered"
	// Ended is one that runs no more and whose containers are still there.
	Ended State = "ended"
	// Gone is one of which the machine has nothing left.
	Gone State = "gone"
)

// Purpose is what a runner was started for.
type Purpose string

const (
	// Job is a runner that takes one job of its scale set.
	Job Purpose = "job"
	// Proof is one that only shows whether a runner starts. It gets no order.
	Proof Purpose = "proof"
)

// Runner is one runner of a scale set, as it was last written down.
type Runner struct {
	// ID is the number of its row. Among those that are there, the newest has
	// the highest.
	ID      int64
	Size    Size
	Purpose Purpose
	State   State
	// Ordered, Busy and Ended are when it got its order, when it said that it
	// has a job and when it ended. Each is zero until then.
	Ordered, Busy, Ended time.Time
	// Settled is when it was known that GitHub's number has its job no more.
	// One that cannot have had a job settles as it ends.
	Settled time.Time
}

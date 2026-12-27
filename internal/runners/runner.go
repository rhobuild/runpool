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
	ID int64
	// Name is the one that it has at GitHub and on the machine. No other has it.
	Name    string
	Set     int64 // the row of its scale set, or zero when it is of none
	Profile string
	Size    Size
	Purpose Purpose
	State   State
	// Number is GitHub's own of it, and zero until its order.
	Number int64
	// Ordered, Busy and Ended are when it got its order, when it said that it
	// has a job and when it ended. Each is zero until then.
	Ordered, Busy, Ended time.Time
	// Deadline is when its order ends, whatever its job does.
	Deadline time.Time
	// Left is when GitHub was known to have it no more.
	Left time.Time
	// Settled is when it was known that GitHub's number has its job no more.
	// One that cannot have had a job settles as it ends. One that has not ended goes
	// on though GitHub closed its job.
	Settled time.Time
}

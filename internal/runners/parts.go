// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"time"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

// Book is where the life of a runner is written down. Each call is one change, which may
// have been made when it gives an error, so a step that is told again changes nothing.
type Book interface {
	// Ready comes before GitHub is asked for the runner.
	Ready(ctx context.Context, id int64) error
	// Ordered comes before the credential leaves.
	Ordered(ctx context.Context, id, number int64, deadline time.Time) error
	Busy(ctx context.Context, id int64) error
	Ended(ctx context.Context, id int64, end End) error
	// Gone frees the place of a runner.
	Gone(ctx context.Context, id int64) error
	// Left says that GitHub has the runner no more.
	Left(ctx context.Context, id int64) error
	// StartFailed counts one more start of a set that failed in a row, each time that it is
	// told, and keeps for how long the next one waits. StartWorked ends both.
	StartFailed(ctx context.Context, set int64, wait time.Duration) error
	StartWorked(ctx context.Context, set int64) error
	// Runners are those that are not over: each that is not gone, that GitHub may still
	// have, or that has not settled.
	Runners(ctx context.Context) ([]Runner, error)
}

// Ledger is the Book of a whole machine: it also gives a runner its place there, and keeps
// what the count of a scale set found.
type Ledger interface {
	Book
	// Add gives a runner its row, which is its place until it is gone. The room is what all of
	// them may take together, and one that does not fit in it is refused.
	Add(ctx context.Context, r Runner, room Size) (Runner, error)
	// Settle is of the runners of a set that ended before a moment: no number of it has their
	// jobs any more.
	Settle(ctx context.Context, set int64, endedBefore time.Time) error
	// Counted keeps how many jobs a set has, when its runners showed it and no message said it.
	Counted(ctx context.Context, set int64, assigned int) error
}

// ErrOver is of a step that a runner has behind it, or that is of none: the book would
// refuse it each time.
var ErrOver = errors.New("the book has no such step for it")

// End is how a runner ended.
type End struct {
	Exit    *int   // nil when nobody saw it
	Outcome string // why, when it did not end by itself
	NoJob   bool   // it cannot have had one
}

// The outcomes of a runner that did not end by itself.
const (
	TimedOut  = "job_timeout"
	TakenBack = "taken_back"
	JobClosed = "job_closed" // by GitHub, and it went on
)

// Exit is what the machine knows of the end of a runner.
type Exit struct {
	Code int
	At   time.Time
}

// Machine is where the runners are.
type Machine interface {
	// Run makes what a runner needs and gives how it ended. It asks for
	// the credential once, when the runner waits for it, and hands it over at once. With
	// an error the containers may be there all the same.
	Run(ctx context.Context, r Runner, ask func(ctx context.Context) (secret.Text, error), tell Tell) (Exit, error)
	// Stay takes up a runner that may have its credential, and hears all that it said.
	Stay(ctx context.Context, name string, tell Tell) (Exit, error)
	// Stop gives a runner the time to cancel its job, and then ends it.
	Stop(ctx context.Context, name string) error
	// Remove asks what there is of a runner, and takes it away.
	Remove(ctx context.Context, name string) error
	// Owned names each runner of which there is something. With an error it may lack some, and
	// with ErrNoAnswer in it nobody was there to say it.
	Owned(ctx context.Context) (names []string, err error)
}

// ErrNotThere is of a runner that the machine does not have. No other error of Stay, or
// of Run after the credential was asked for, says that the runner is over.
var ErrNotThere = errors.New("the machine does not have it")

// ErrNoAnswer is of an engine that does not answer. One that refuses, or that cannot read
// something of what it has, does.
var ErrNoAnswer = errors.New("the engine does not answer")

// Tell is what the machine tells while a runner lives. Neither may wait.
type Tell struct {
	Busy    func()          // the runner has a job; it is said again each minute
	Trouble func(err error) // something that ends nothing
}

// GitHub is one scale set there. Each call ends by itself. An error that has a Limited in
// it asks to wait.
type GitHub interface {
	// NewRunner is sent once. After an error there may be a runner of that name.
	NewRunner(ctx context.Context, name string) (number int64, credential secret.Text, err error)
	RunnerNamed(ctx context.Context, name string) (number int64, found bool, err error)
	// RemoveRunner says whether GitHub has the runner no more. It keeps one that has a job.
	RemoveRunner(ctx context.Context, number int64) (left bool, err error)
}

// Limited is an error by which GitHub asks to wait.
type Limited struct {
	For time.Duration // zero when it does not say how long
	Err error
}

func (l *Limited) Error() string { return l.Err.Error() }
func (l *Limited) Unwrap() error { return l.Err }

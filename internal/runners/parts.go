// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runners

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

// Book is where the life of a runner is written down. Each call is one change, which may
// have been made when it gives an error, so a step that is told again changes nothing. Any may be
// told late, and those that the count goes by, that a runner has a job and that it finished, say
// when it came about. An error that is context.DeadlineExceeded is of a book that gave no answer in
// its time, and any other is a refusal.
type Book interface {
	// MarkRunnerProvisioned comes before GitHub is asked for the runner. Its start went well, which
	// ends the failures in a row of its scale set and of its image.
	MarkRunnerProvisioned(ctx context.Context, id int64) error
	// MarkRunnerRegistered comes before the credential leaves.
	MarkRunnerRegistered(ctx context.Context, id, githubID int64, stopDueAt time.Time) error
	// RecordRunnerBusy keeps since when a runner has a job.
	RecordRunnerBusy(ctx context.Context, id int64, at time.Time) error
	// MarkRunnerFinished keeps how a runner finished, with what that says of its scale set and of its
	// image. A probe of no set says nothing there of its image: whoever tried it does.
	MarkRunnerFinished(ctx context.Context, id int64, end End) error
	// MarkRunnerRemoved frees the place of a runner.
	MarkRunnerRemoved(ctx context.Context, id int64) error
	// RecordRunnerAbsent says that GitHub has no such runner.
	RecordRunnerAbsent(ctx context.Context, id int64) error
	// Runners are those that are not over: each that is not removed, that GitHub may still
	// have, or whose job it may still count.
	Runners(ctx context.Context) ([]Runner, error)
}

// Ledger is the Book of a whole machine: it also gives a runner its place there, and keeps
// what the count of a scale set found.
type Ledger interface {
	Book
	// AddRunner gives a runner its row, which is its place until it is removed, and gives it back as
	// it is there. That of a scale set begins in the image that its profile has now, and that of none
	// in its own. The room is what all of them may take together, and one that does not fit in it is
	// refused. An error with ErrOver in it is of this runner alone, and after any other the book is
	// taken to have a place for none.
	AddRunner(ctx context.Context, r Runner, room Resources) (Runner, error)
	// HasImage says whether a runner of a scale set of this profile has an image to begin in. It is asked
	// before the room is shared, since room would be kept for one that is refused. It may not wait.
	HasImage(profile string) bool
	// RecordJobsUncounted is of the runners of a set that finished before a moment: no number
	// of it has their jobs any more.
	RecordJobsUncounted(ctx context.Context, scaleSetID int64, finishedBefore time.Time) error
	// RecordAssignedJobs keeps how many jobs a set has, when its runners showed it and no
	// message said it. A later number stays: a message may have come since.
	RecordAssignedJobs(ctx context.Context, scaleSetID int64, shown Number) error
}

// ErrOver is of a step that a runner has behind it, or that is of no runner, of a scale set that is
// retired, of an image in which none begins any more or of a profile that has none: the book would
// refuse it each time, and takes the steps of others.
var ErrOver = errors.New("the book has no such step for it")

// End is how a runner finished.
type End struct {
	At         time.Time // when it was seen to finish
	ExitCode   *int      // nil when it is not known
	StopReason string    // why, when it is known that it did not finish by itself
	NoJob      bool      // it cannot have had one
	// Started says that its start went well, which its row may not say yet, and Failed how it failed.
	// Of a runner that an earlier controller made neither is known.
	Started bool
	Failed  *StartFailure
	// Vain says that it started and took no job, though nobody let it go for want of one. It is nil
	// also when nobody knows, as of a runner that had its credential from an earlier controller.
	Vain *Vain
}

// StartFailure is what a start that failed says of the next one.
type StartFailure struct {
	Wait    time.Duration // how long its scale set starts nobody
	OfImage bool          // what is wrong is in its image, as ErrUnfit says
}

// Vain is what a runner that took no job says of the next one.
type Vain struct {
	Why  string
	Wait time.Duration // how long its scale set starts nobody
}

// LogValue is what the log says of an end.
func (e End) LogValue() slog.Value {
	said := []slog.Attr{slog.Time("at", e.At)}
	if e.ExitCode != nil {
		said = append(said, slog.Int("exit_code", *e.ExitCode))
	}
	if e.StopReason != "" {
		said = append(said, slog.String("stop_reason", e.StopReason))
	}
	return slog.GroupValue(said...)
}

// Why a runner did not finish by itself.
const (
	JobTimeout   = "job_timeout"
	ScaledDown   = "scaled_down"
	JobCompleted = "job_completed" // for GitHub, and it went on
)

// Exit is what the machine knows of the end of a runner.
type Exit struct {
	Code int
	At   time.Time
}

// Ends is how long a runner has to end its job once it is stopped: it gives each program some seconds,
// and then tells GitHub how the job ended.
const Ends = time.Minute

// Machine is where the runners are.
type Machine interface {
	// Run makes what a runner needs and gives how it ended. It asks for
	// the credential once, when the runner waits for it, and hands it over at once. With
	// an error the containers may be there all the same.
	Run(ctx context.Context, r Runner, ask func(ctx context.Context) (secret.Text, error), tell Tell) (Exit, error)
	// Stay takes up a runner that may have its credential, and hears all that it said.
	Stay(ctx context.Context, name string, tell Tell) (Exit, error)
	// Stop gives a runner the time of Ends to cancel its job, and then ends it.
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

// ErrUnfit is of a runner whose image has not all that a job needs, on whichever machine. No other
// error of a start says that the image is what is wrong, though it may be.
var ErrUnfit = errors.New("no runner begins in its image")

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
	NewRunner(ctx context.Context, name string) (githubID int64, credential secret.Text, err error)
	RunnerNamed(ctx context.Context, name string) (githubID int64, found bool, err error)
	// RemoveRunner says whether GitHub has no such runner now. It keeps one that has a job.
	RemoveRunner(ctx context.Context, githubID int64) (absent bool, err error)
}

// Access gives who asks GitHub about a scale set as things are now, and the pause of the
// credential by which he does. It is asked for before each question, since a set enters before
// its credential is known and may get another one. The two come together, or a question by one
// credential would hold up another. Both are nil while nobody knows the credential, and then
// GitHub is asked for nothing. It may not wait. It has to answer until its set is closed and over,
// and is asked for no more after that.
type Access func() (GitHub, *Hold)

// Limited is an error by which GitHub asks to wait.
type Limited struct {
	For time.Duration // zero when it does not say how long
	Err error
}

func (l *Limited) Error() string { return l.Err.Error() }
func (l *Limited) Unwrap() error { return l.Err }

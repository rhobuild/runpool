// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/runners"
)

// Entry is one address of the configuration, and who may ask there for which profiles.
type Entry struct {
	Address     address.Address
	RunnerGroup string // the runner group by its name, or empty at a repository
	Credential  string // the name of the one by which GitHub is asked
	CacheVolume bool   // each job there gets a cache volume, which a repository alone may ask for
	// AcceptsPublic says that public repositories may have jobs there, though anybody can send them one.
	AcceptsPublic bool
	Profiles      []Profile
}

// Profile is what of a profile makes a scale set.
type Profile struct {
	Name   string
	Labels []string // beside the name
}

// Parts is what the scale sets of one machine are kept with.
type Parts struct {
	Entries      []Entry
	Architecture string // of the machine: x64 or arm64
	// GitHub gives who asks about an address by a credential, as that one is now. It may wait
	// some seconds for the secret. Its error is of a credential that cannot be used.
	GitHub func(ctx context.Context, credential, url string) (GitHub, error)
	// Hold gives the pause of a credential, the same one that the runners of its sets have.
	Hold func(credential string) *runners.Hold
	Book Book
	Pool Pool
	// Passed is told that the work goes on, and what fails that no row says, or nothing: once each pass
	// has ended, and after each part of one that waits for GitHub or for the book. It may not wait.
	Passed func(failed error)
	Log    *slog.Logger
}

// Book is where the sets are written down. Each call is one change, which may have been made
// when it gives an error, so the rows are read again before anything is told twice.
type Book interface {
	// ScaleSets gives every set that is not retired, the oldest first.
	ScaleSets(ctx context.Context) ([]Row, error)
	// EnsureScaleSet gives the set that is wanted, with its URL and its group as they are now, but for
	// the ids. When there is none it makes one, whose name no other set of this store ever has.
	EnsureScaleSet(ctx context.Context, w Wanted) (Row, error)
	// MarkScaleSetServing keeps the id of a set that GitHub has, which serves by it from then on
	// until it is retired. No other set of the target has that id meanwhile.
	MarkScaleSetServing(ctx context.Context, id int64, githubID int) error
	// FailScaleSet has a set fail that does not serve, and keeps why.
	FailScaleSet(ctx context.Context, id int64, code, message string) error
	// FailScaleSetMadeOtherwise has a set fail that GitHub has and that is not as it was asked
	// for. It keeps its id too, in the same change.
	FailScaleSetMadeOtherwise(ctx context.Context, id int64, githubID int, code, message string) error
	// SetScaleSetError says what is wrong with a set that has not failed, and
	// ClearScaleSetError ends it.
	SetScaleSetError(ctx context.Context, id int64, code, message string) error
	ClearScaleSetError(ctx context.Context, id int64) error
	// Kept is what a row has of a message, which may be no more than its beginning.
	Kept(message string) string
	// RetireScaleSet is of a set that nobody wants any more, or that GitHub lost. When it is wanted
	// EnsureScaleSet makes another one beside it.
	RetireScaleSet(ctx context.Context, id int64) error
	// MarkScaleSetRetired is of a set that was retiring and that GitHub has no more, or that is
	// given up, once neither the machine nor GitHub has a runner of it. Nothing gives it again.
	MarkScaleSetRetired(ctx context.Context, id int64) error
	// RecordUnservedTargets keeps the whole list of those that have no set to say why. No two
	// have the same address and group, in any capitals.
	RecordUnservedTargets(ctx context.Context, targets []UnservedTarget) error

	// Runners are those that are not over: the machine or GitHub may still have each.
	Runners(ctx context.Context) ([]Runner, error)
	// RecordRunnerAbsent says that GitHub has no such runner.
	RecordRunnerAbsent(ctx context.Context, runnerID int64) error
}

// UnservedTarget is an address with a runner group that no set serves, and why.
type UnservedTarget struct {
	URL, RunnerGroup string // as the configuration has them
	ErrorInfo
}

// is says whether two are of one address and group, whose names have any capitals.
func (t UnservedTarget) is(other UnservedTarget) bool {
	return strings.EqualFold(t.URL, other.URL) && strings.EqualFold(t.RunnerGroup, other.RunnerGroup)
}

// Runner is what a set waits for before it is deleted.
type Runner struct {
	ID, ScaleSetID      int64     // the rows of the two
	RemovedAt           time.Time // since when the machine has nothing of it, or zero
	AbsentAtGitHubSince time.Time // since when GitHub has no such runner, or zero
}

// Reader reads what GitHub has at one address, by one credential, and can change nothing there. Each call
// ends by itself. Its error has one Failure in it when GitHub gave no answer that serves or none at all,
// and a runners.Limited too when GitHub asks to wait. One with no Failure is of this program or of a
// stop. None of these is a silence.
type Reader interface {
	// TargetGitHubID is the id of what the address names, which another name does not change. It
	// is not asked of an enterprise, which has none.
	TargetGitHubID(ctx context.Context) (int64, error)
	// Groups gives every runner group of the address. A repository has one, the default.
	Groups(ctx context.Context) ([]RunnerGroup, error)
	SetNamed(ctx context.Context, runnerGroupGitHubID int, name string) (set Set, found bool, err error)
	SetByID(ctx context.Context, githubID int) (set Set, found bool, err error)
}

// GitHub is a Reader that changes the sets of its address too. An error with no Failure may then be of a
// set that was made otherwise than asked.
type GitHub interface {
	Reader
	// MakeSet is sent once. A set that comes with an error is there and is not the one that was
	// asked for. With any other error there may be one all the same.
	MakeSet(ctx context.Context, runnerGroupGitHubID int, name string, labels []string) (Set, error)
	DeleteSet(ctx context.Context, githubID int) error
}

// Failure is a call to GitHub that failed.
type Failure struct {
	Status  int    // of the answer, or zero when none came
	Request string // GitHub's id of the call, or empty
	Err     error
}

func (f *Failure) Error() string { return f.Err.Error() }
func (f *Failure) Unwrap() error { return f.Err }

// Set is a scale set as GitHub tells of it.
type Set struct {
	GitHubID, RunnerGroupGitHubID int
	Name                          string
	Labels                        []string
	Updates                       bool // its runners may update themselves, and stay no more those of the image
}

// Pool serves the sets. Neither call waits. Each is told again while it holds, with the set as
// it is then, so what was told last is what counts.
type Pool interface {
	// Serve lets a set take jobs, unless its row says Closed, and says whether it does by now: it has
	// an open session, and nothing else keeps it closed. Until then the set of before keeps the labels
	// of both. A set that is closed has its session at zero, and its runners go on to their end.
	Serve(r Row) (open bool)
	// Close lets it take none, also one that was never served here: it announces zero, its
	// runners go on to their end, and then its session is closed. It says whether nothing of
	// this is left. A row with no credential is one that nobody can ask GitHub about yet.
	Close(r Row) (over bool)
}

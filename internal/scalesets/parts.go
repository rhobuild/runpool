// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"log/slog"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/runners"
)

// Entry is one address of the configuration, and who may ask there for which profiles.
type Entry struct {
	Address    address.Address
	Group      string // the runner group by its name, or empty at a repository
	Credential string // the name of the one by which GitHub is asked
	Profiles   []Profile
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
	// GitHub gives who asks about an address by a credential, as that one is now. Its error
	// is of a credential that cannot be used.
	GitHub func(credential, url string) (GitHub, error)
	// Hold gives the pause of a credential, the same one that the runners of its sets have.
	Hold func(credential string) *runners.Hold
	Book Book
	Pool Pool
	Log  *slog.Logger
}

// Book is where the sets are written down. Each call is one change, which may have been made
// when it gives an error, so the rows are read again before anything is told twice.
type Book interface {
	// Sets gives every set, the oldest first.
	Sets(ctx context.Context) ([]Row, error)
	// Add gives the set that is wanted, with its URL and the name of its group as they are now.
	// When there is none it makes one, whose name no other set of this store ever has.
	Add(ctx context.Context, w Wanted) (Row, error)
	// Made keeps the number of a set that GitHub has, which serves from then on.
	Made(ctx context.Context, id int64, number int) error
	// Refuse closes a set here, and says why.
	Refuse(ctx context.Context, id int64, code, text string) error
	// Otherwise closes one that GitHub has and that is not as it was asked for. It keeps its
	// number too, in the same change.
	Otherwise(ctx context.Context, id int64, number int, code, text string) error
	// Trouble says what is wrong with a set that is not refused, and Mended ends it.
	Trouble(ctx context.Context, id int64, code, text string) error
	Mended(ctx context.Context, id int64) error
	// Retire is of a set that nobody wants any more.
	Retire(ctx context.Context, id int64) error
	// Delete ends the row of a set that leaves, once each of its runners is gone and has left.
	Delete(ctx context.Context, id int64) error
	// Closed keeps the whole list of the entries that are closed and have no set to say why.
	Closed(ctx context.Context, entries []Closed) error

	// Runners are those that are not over: the machine or GitHub may still have each.
	Runners(ctx context.Context) ([]Runner, error)
	// Left says that GitHub has a runner no more.
	Left(ctx context.Context, runner int64) error
}

// Closed is an entry that serves nobody, and why.
type Closed struct {
	URL, Group string // as the configuration has them
	Trouble
}

// Runner is what a set waits for before it is deleted.
type Runner struct {
	ID, Set int64     // the rows of the two
	Gone    time.Time // since when the machine has nothing of it, or zero
	Left    time.Time // since when GitHub has it no more, or zero
}

// GitHub is asked about one address by one credential. Each call ends by itself, and its error
// has a Failure in it. One by which GitHub asks to wait has a runners.Limited too.
type GitHub interface {
	// Number is GitHub's own of the address, which another name does not change. It is not
	// asked of an enterprise, which has none.
	Number(ctx context.Context) (string, error)
	// Groups gives every runner group of the address. A repository has one, the default.
	Groups(ctx context.Context) ([]Group, error)
	// MakeSet is sent once. A set that comes with an error is there and is not the one that was
	// asked for. With any other error there may be one all the same.
	MakeSet(ctx context.Context, group int, name string, labels []string) (Set, error)
	SetNamed(ctx context.Context, group int, name string) (set Set, found bool, err error)
	SetByID(ctx context.Context, number int) (set Set, found bool, err error)
	DeleteSet(ctx context.Context, number int) error
}

// Failure is a call to GitHub that failed.
type Failure struct {
	Status int // of the answer, or zero when none came
	Err    error
}

func (f *Failure) Error() string { return f.Err.Error() }
func (f *Failure) Unwrap() error { return f.Err }

// Set is a scale set as GitHub tells of it.
type Set struct {
	Number, Group int
	Name          string
	Labels        []string
	Updates       bool // its runners may update themselves, and stay no more those of the image
}

// Pool serves the sets. Neither call waits. Each is told again while it holds, with the set as
// it is then, so what was told last is what counts.
type Pool interface {
	// Serve lets a set take jobs, and says whether it has an open session.
	Serve(r Row) (open bool)
	// Close lets it take none, also one that was never served here: it announces zero, its
	// runners go on to their end, and then its session is closed. It says whether nothing of
	// this is left. A row with no credential is one that nobody can ask GitHub about yet.
	Close(r Row) (over bool)
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package runnerimage has the image of each profile on the machine, and says in which one
// the next runner of a profile begins.
//
// An image is followed by its reference, the name that the configuration gives it, so
// profiles with one reference share one image. A tag is asked for each hour, and a digest
// never moves. What the reference has now is pulled and checked while the image in force
// serves on, and no runner of a job begins in one that did not pass on this machine. The
// rows of the images say how far each one came, and the next controller goes on from there.
package runnerimage

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// Profile is what of a profile says in which image its runners begin.
type Profile struct {
	Name       string
	Image      string // with a tag or a digest, or empty for Parts.Default
	Credential string // that of the registry of the image, or empty when anybody may pull it
}

// Image is what names the image that a runner begins in.
type Image struct{ Reference, Digest, RunnerVersion string }

// Parts is what the images of one machine are kept with.
type Parts struct {
	// Profiles are those of the configuration, which is read once. The ones that name the same
	// image are tried in this order, for a login that opens it and for a check that it passes.
	Profiles []Profile
	// Default is the image of each profile that names none, by its digest: the one that this
	// release was tested with.
	Default      string
	Architecture string // of the machine, in the words of Go
	Engine       Engine
	Book         Book
	// Login gives what opens a registry by a credential. It may wait some seconds.
	Login func(ctx context.Context, credential, registry string) (*engine.Login, error)
	// Heard is told what came of each question by a login, and gives the error to tell.
	Heard func(credential string, err error) error
	// Free gives how many bytes are free on the disk of the images, or none while it has no room for
	// another one. It does not wait.
	Free  func() int64
	Check Check
	// Passed is told of each pass over the images, with what is wrong that no row says: what failed
	// in it on this machine, and why a reference has no digest yet. One comes each minute at least,
	// and after each change of what Of and Missing say, whatever a registry or a check does. Before
	// the first one nothing is known, so no profile is to be closed for want of an image.
	Passed func(err error)
	Log    *slog.Logger
}

// Check starts a runner with no job in an image, as those of a profile start, and gives the
// version that the runner says it has. The image is the one of a row that is there, by the
// reference and the digest in of, and found is how the machine has it. A check may wait for
// room behind the jobs of the machine, and ends when its context does. It gives ErrUnfit when
// no runner of the profile can begin in the image, and ErrProfile when none can in any. After
// each error but the first of these it is asked again, since it says nothing of the image.
type Check func(ctx context.Context, profile string, of Image, found engine.Image) (runnerVersion string, err error)

// ErrProfile is of a profile of which no runner begins on this machine, in whichever image.
var ErrProfile = errors.New("the profile takes no job on this machine")

// ErrUnfit is of an image in which no runner of a profile can begin, whichever machine tries.
var ErrUnfit = errors.New("the image does not serve")

// Engine is what is asked of the one that has the images.
type Engine interface {
	Digest(ctx context.Context, tag string, login *engine.Login) (string, error)
	Image(ctx context.Context, name string) (engine.Image, error)
	Pull(ctx context.Context, name, architecture string, login *engine.Login) (engine.Image, error)
	RemoveImage(ctx context.Context, name string) error
}

// Book is where the images are written down. Each call is one change, which may have been
// made when it gives an error, so the rows are read again before the next one.
type Book interface {
	// Images gives every image that is not forgotten.
	Images(ctx context.Context) ([]Row, error)
	// ProposeImage makes an image a candidate, unless it has a state that is not Retiring, and
	// retires any other candidate or failed one of its reference. Preexisting counts for a row
	// that was not there.
	ProposeImage(ctx context.Context, id ID, preexisting bool) error
	// ClaimImage is of a Preexisting one that the machine has no more. What comes in its place is
	// Runpool's.
	ClaimImage(ctx context.Context, id ID) error
	// PassImage keeps that an image passed its check, and makes it the current one.
	PassImage(ctx context.Context, id ID, runnerVersion string) error
	// MakeImageCurrent is of an image that had passed already.
	MakeImageCurrent(ctx context.Context, id ID) error
	// FailImage keeps why a candidate does not serve, or why one that had failed still does not.
	FailImage(ctx context.Context, id ID, why ErrorInfo) error
	// ReturnToPreviousImage fails the current image, and makes the previous one current.
	ReturnToPreviousImage(ctx context.Context, failed ID, why ErrorInfo) error
	// SetImageError says what is wrong with an image that keeps its state, which is neither
	// Failed nor Retiring, and ClearImageError ends it. Nobody else writes one.
	SetImageError(ctx context.Context, id ID, what ErrorInfo) error
	ClearImageError(ctx context.Context, id ID) error
	// RetireImages is of a reference that no profile has any more.
	RetireImages(ctx context.Context, reference string) error
	// ForgetImage ends the row of an image that is Retiring and in no use.
	ForgetImage(ctx context.Context, id ID) error
}

// ID is what a row is known by. One digest of two references is two rows.
type ID struct{ Reference, Digest string }

// Row is an image as the book has it.
type Row struct {
	ID
	RunnerVersion string // or none until a check said it
	State         State
	ErrorInfo
	TriedAt       time.Time // of a failed one, when it last failed
	Passed        bool      // its last check on this machine, since when it did not fail
	StartFailures int       // of its last starts, as many as failed in a row
	Preexisting   bool      // the machine had it before Runpool did, so Runpool never removes it
	InUse         bool      // the machine may still have a runner that began in it
}

// ErrorInfo is what is wrong with an image: a code for a program, and a text for a person.
type ErrorInfo struct{ Code, Message string }

// State is what an image is among those of its reference. There may be several that are
// Retiring, and one of each other.
type State string

const (
	Candidate State = "candidate" // it waits to be here and to be checked
	Current   State = "current"   // runners begin in it
	Previous  State = "previous"  // the way back, until a job finished in the current one
	Failed    State = "failed"
	Retiring  State = "retiring" // none begins in it any more
)

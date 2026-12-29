// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package engine is the container engine as Runpool needs it: what may be asked of one,
// and what goes in and comes out. It reaches no engine. A package below it serves the
// interface Engine by the API of one, and the types of that API stay in there. So the code
// that runs the jobs knows none, and its tests have one in memory that is lost, or that
// refuses, when they say so.
package engine

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"time"
)

// What an engine answers, for whoever does another thing after one of these. Its own words
// go with each, for whoever reads.
var (
	// ErrNotFound: what was asked for is not there. An engine that did not say is another
	// thing.
	ErrNotFound = errors.New("the daemon has no such object")
	// ErrAlreadyExists: something has the name of what was to be made, whoever made it.
	ErrAlreadyExists = errors.New("an object of that name already exists")
	// ErrUnavailable: the engine did not answer, or was lost before its answer ended.
	ErrUnavailable = errors.New("the daemon could not be reached")
	// ErrForeignResource: what has the expected name is of another owner. To use it would
	// run a job on what is not its own, and later remove it.
	ErrForeignResource = errors.New("an object with the expected name exists but is not owned by this lease")
)

// Engine is what Runpool asks of the program that runs its containers. It asks
// for what a job needs and never names a driver, a runtime or an option, since
// another engine closes a network in another way. Whoever uses an engine declares
// the few calls that he needs.
//
// What is not there is ErrNotFound, and an engine that does not answer is
// ErrUnavailable. A call that makes something may have made it and still give an
// error, so after any error of one the caller asks Owned and removes what he
// finds. Each call ends when its context does, and the engine may go on: what it
// makes then can come after that answer, so the caller asks again later. Nothing is
// made for an owner with no instance, since nobody would find it.
type Engine interface {
	Facts(ctx context.Context) (Facts, error)
	// Self gives the container that this program runs in, or the reason why it
	// was not found.
	Self(ctx context.Context) (Self, error)
	Close() error

	// Digest asks a registry which image a tag has now. With no login it asks as
	// anybody does. The login has to be of the registry in that name. An error of
	// Digest or of Pull says the image and shows neither the user nor the password.
	Digest(ctx context.Context, tag string, login *Login) (string, error)
	// Image reads an image that this machine has.
	Image(ctx context.Context, name string) (Image, error)
	// Pull brings an image by a name with its digest, for an architecture in the
	// words of Go. The login has to be of the registry in that name. One that came for
	// another architecture is ErrOtherArchitecture. An engine that saw before that there
	// is none for this one tells it as any other failure. A registry that wants to be left
	// alone for a while is ErrLimited, here and in Digest.
	Pull(ctx context.Context, name, architecture string, login *Login) (Image, error)
	Images(ctx context.Context) ([]Image, error)
	// RemoveImage takes the ID of an image, or its name with its digest. It forces
	// nothing: an image that a container has, running or not, stays, and that is
	// ErrInUse.
	RemoveImage(ctx context.Context, name string) error

	// Uplink gives the network by which the gateways of an instance leave the
	// machine, and on which none reaches another. The first call makes it. One of
	// the instance that is made in another way is an error, and stays: gateways may
	// be on it. When its name is of somebody else, that is ErrForeignResource.
	Uplink(ctx context.Context, instance string) (Network, error)
	// OpenJobNetwork makes a network that reaches its own containers alone, and
	// starts on it and on the uplink the gateway, whose instance and runner it
	// takes. The policy of a gateway names both ranges, so Input gives it after. An
	// uplink that is not the one of its instance is ErrForeignResource.
	OpenJobNetwork(ctx context.Context, uplink Network, gateway Container) (JobNetwork, error)
	// Ranges are the IPv4 ones of every network of the engine, whoever made it. A
	// network whose addresses come from outside the engine has none.
	Ranges(ctx context.Context) ([]netip.Prefix, error)
	// Changes tells each time that a network comes or goes, until its context
	// ends or the engine is lost. Both are errors: it never ends well. What changes
	// before the engine listens is told by nobody, and neither is that moment. So
	// whoever listens reads Ranges again when he begins and from time to time.
	Changes(ctx context.Context, changed func()) error

	// Create makes a container that Check accepts, and does not start it. A network
	// that is not of its NetworkOwner is ErrForeignResource: on that of another job
	// it would reach what is not its own.
	Create(ctx context.Context, c Container) (id string, err error)
	// Copy puts the files of a plain tar in a container that never started, from
	// its root on. A tar that can be closed is closed, so whoever writes one for it
	// never waits for a reader that left. An engine that is lost while the tar gives
	// nothing may show with its next bytes alone.
	Copy(ctx context.Context, id string, plainTar io.Reader) error
	// Start starts a container once. One that runs is no error, since whoever lost
	// an answer asks again. One that ended is an error, or its work is done twice.
	Start(ctx context.Context, id string) error
	// Input writes one line and closes the input of the container. With no error
	// the line was written, which does not say that anybody read it. A second one
	// may be lost, and that is no error.
	Input(ctx context.Context, id, line string) error
	// Output gives by Lines what a container wrote on its standard output from a
	// moment on, or from its start with a zero one, until it ends. With no error
	// the container has ended: an engine that goes away before is an error. It
	// never reads the standard error. Both fill the log of the container, and when
	// more comes than its limit before it is read, the oldest lines are missing and
	// nothing says so.
	Output(ctx context.Context, id string, since time.Time, b Bound, each func(line []byte)) (dropped int64, err error)
	State(ctx context.Context, id string) (State, error)
	// Wait gives the state of a container once it does not run.
	Wait(ctx context.Context, id string) (State, error)
	// Stop asks a container to end, and ends it when the time of its limits is over.
	Stop(ctx context.Context, id string) error
	// Run starts a program in a gateway that runs, and in no other container. It
	// keeps the first bytes of all that it writes, up to a limit that has to be
	// said, and says how many it dropped. The program ends with its gateway, and
	// goes on when the context of the call ends.
	Run(ctx context.Context, gateway string, program []string, input []byte, limit int) (code int, output []byte, dropped int64, err error)

	// MakeVolume makes a volume that outlives its containers, for a part that is of
	// volumes. One of the same name and owner serves, and one of another owner is ErrForeignResource.
	MakeVolume(ctx context.Context, name string, o Owner) error
	// Owned lists the containers, networks and volumes that have all that an owner
	// says: with an instance alone, those of each part and runner. It asks of nothing
	// else, nor of another kind than that of the part, so what is wrong there takes
	// none of its time. With AnyInstance it lists what is of any instance, what has
	// no part too. An empty instance is an error, so nobody lists the work of others
	// by forgetting whose he asks. With any other error it gives what it could read:
	// one that is broken hides none of the others.
	Owned(ctx context.Context, of Owner) ([]Object, error)
	// Remove takes an object away: a container also while it runs, and with the
	// volumes that go with it. It reads the labels again before. One with no part,
	// or with another owner than o has, is ErrForeignResource. One that is there no
	// more is no error.
	Remove(ctx context.Context, o Object) error
}

// ShortID gives as much of the id of an object as the programs of an engine show.
func ShortID(id string) string { return id[:min(len(id), 12)] }

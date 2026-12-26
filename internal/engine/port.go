// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"context"
	"io"
	"net/netip"
	"time"
)

// Engine is what Runpool asks of the program that runs its containers. It asks
// for what a job needs and never names a driver, a runtime or an option, since
// another engine closes a network in another way. Whoever uses an engine declares
// the few calls that he needs.
//
// What is not there is ErrNotFound, and an engine that does not answer is
// ErrUnavailable. A call that makes something may have made it and still give an
// error, so after any error of one the caller asks Owned and removes what he
// finds.
type Engine interface {
	Facts(ctx context.Context) (Facts, error)
	// Self gives the container that this program runs in, or the reason why it
	// was not found.
	Self(ctx context.Context) (Self, error)
	Close() error

	// Digest asks a registry which image a tag has now. With no login it asks as
	// anybody does.
	Digest(ctx context.Context, tag string, login *Login) (string, error)
	// Image reads an image that this machine has.
	Image(ctx context.Context, name string) (Image, error)
	// Pull brings an image by a name with its digest, for an architecture in the
	// words of Go. The login has to be of the registry in that name.
	Pull(ctx context.Context, name, architecture string, login *Login) (Image, error)
	Images(ctx context.Context) ([]Image, error)
	RemoveImage(ctx context.Context, id string) error

	// Uplink gives the network by which the gateways of an instance leave the
	// machine. The first call makes it.
	Uplink(ctx context.Context, instance string) (Network, error)
	// OpenJobNetwork makes a network that reaches its own containers alone, and
	// starts on it and on the uplink the gateway, whose instance and runner it
	// takes. The policy of a gateway names both ranges, so Input gives it after.
	OpenJobNetwork(ctx context.Context, uplink Network, gateway Container) (JobNetwork, error)
	// Ranges are those of every network of the engine, whoever made it.
	Ranges(ctx context.Context) ([]netip.Prefix, error)
	// Changes tells each time that a network comes or goes, until its context
	// ends or the engine is lost.
	Changes(ctx context.Context, changed func()) error

	// Create makes a container that Check accepts, and does not start it.
	Create(ctx context.Context, c Container) (id string, err error)
	// Copy puts the files of a plain tar in a container that never started.
	Copy(ctx context.Context, id string, plainTar io.Reader) error
	Start(ctx context.Context, id string) error
	// Input writes one line and closes the input of the container. With no error
	// the line was written, which does not say that anybody read it.
	Input(ctx context.Context, id, line string) error
	// Output gives by Lines what a container wrote on its standard output from a
	// moment on, or from its start with a zero one, until it ends. It never reads
	// the standard error.
	Output(ctx context.Context, id string, since time.Time, b Bound, each func(line []byte)) (dropped int64, err error)
	State(ctx context.Context, id string) (State, error)
	// Wait gives the state of a container once it does not run.
	Wait(ctx context.Context, id string) (State, error)
	// Stop asks a container to end, and ends it when the time of its limits is over.
	Stop(ctx context.Context, id string) error
	// Run starts a program in a gateway that runs, and in no other container. It
	// keeps the first bytes of its output, up to a limit that has to be said, and
	// drops the rest.
	Run(ctx context.Context, gateway string, program []string, input []byte, limit int) (code int, output []byte, err error)

	// MakeVolume makes a volume that outlives its containers. One of the same
	// name and owner serves, and one of another owner is ErrForeignResource.
	MakeVolume(ctx context.Context, name string, o Owner) error
	// Owned lists the containers, networks and volumes of an instance. With an
	// empty one it lists those of all, and of version 1 among them.
	Owned(ctx context.Context, instance string) ([]Object, error)
	// Remove reads the labels of an object again before it takes it away. One
	// with no part is refused, and one that is there no more is no error.
	Remove(ctx context.Context, o Object) error
}

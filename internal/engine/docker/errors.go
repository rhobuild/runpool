// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"syscall"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// classify names what an error of Docker means and keeps its text: the name is
// for whoever decides, and the text for whoever reads. An error with no name here
// stays as it came.
func classify(err error) error {
	switch {
	case err == nil:
		return nil
	case cerrdefs.IsNotFound(err):
		return fmt.Errorf("%w: %w", engine.ErrNotFound, err)
	case cerrdefs.IsAlreadyExists(err), cerrdefs.IsConflict(err):
		return fmt.Errorf("%w: %w", engine.ErrAlreadyExists, err)
	case cerrdefs.IsUnavailable(err), lost(err):
		return fmt.Errorf("%w: %w", engine.ErrUnavailable, err)
	}
	return err
}

// ofDocker does the same for a call that ends with its context, and then gives the
// error of that context. One that ended with a cause of its own comes from the
// library as a connection that failed, and one that ended in the middle of the
// facts as a text.
func ofDocker(ctx context.Context, err error) error {
	ended := ctx.Err()
	if err == nil || ended == nil {
		return classify(err)
	}
	if errors.Is(err, ended) {
		return err
	}
	return fmt.Errorf("%w: %w", ended, err)
}

// ofRegistry is ofDocker for a question that Docker takes to a registry. There
// "unavailable" is the answer of the registry, which Docker was there to give.
func ofRegistry(ctx context.Context, err error) error {
	if cerrdefs.IsUnavailable(err) && !lost(err) {
		return err
	}
	return ofDocker(ctx, err)
}

// ofRemoval is ofDocker for what is taken away. There a conflict is a thing in
// use, or one that is going already, and no name that is taken.
func ofRemoval(ctx context.Context, err error) error {
	if cerrdefs.IsConflict(err) {
		return err
	}
	return ofDocker(ctx, err)
}

// lost says whether Docker did not answer, or went away in the middle. What a
// registry does to Docker comes as a text, so it is none of these.
func lost(err error) bool {
	return client.IsErrConnectionFailed(err) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET)
}

// ignoreNotFound takes what is there no more for removed, so that a cleanup which
// ran in part can end.
func ignoreNotFound(err error) error {
	if err == nil || cerrdefs.IsNotFound(err) {
		return nil
	}
	return err
}

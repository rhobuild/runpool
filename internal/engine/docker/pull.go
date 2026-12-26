// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"errors"
	"fmt"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

// A pull rests on a registry, which may be away for a moment. It is tried three
// times and no more: who asked for it holds a place while it goes on, and decides
// what to do when the registry is truly down.
const (
	pullAttempts = 3
	betweenPulls = 2 * time.Second
)

// pullWithRetry is apart from the wire, so that a test sees how often it tries
// with no registry that fails.
func pullWithRetry(ctx context.Context, ref string, pause time.Duration,
	once func(context.Context, string) error) error {

	for attempt := 1; ; attempt++ {
		err := once(ctx, ref)
		if err == nil || attempt == pullAttempts || !worthPullingAgain(err) {
			return err
		}
		// A select takes either of two that are ready, so a context that ended is
		// asked for before the pause and not in it alone.
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("pull %s: %w", ref, err)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("pull %s: %w", ref, ctx.Err())
		case <-time.After(pause):
		}
	}
}

// pullOnce waits for the end of a pull, since an error may come in the news of
// its progress, after Docker answered that it goes well.
func pullOnce(cli *client.Client, options client.ImagePullOptions) func(context.Context, string) error {
	return func(ctx context.Context, ref string) error {
		news, err := cli.ImagePull(ctx, ref, options)
		if err != nil {
			return fmt.Errorf("pull %s: %w", ref, err)
		}
		defer news.Close()
		if err := news.Wait(ctx); err != nil {
			return fmt.Errorf("pull %s: %w", ref, err)
		}
		return nil
	}
}

// worthPullingAgain says whether another try may end in another way. It knows the
// answers that stay: an image that is not there, a credential that is refused, a
// name that is none. The rest is tried again, since a network that failed comes
// from Docker as a text of no kind.
func worthPullingAgain(err error) bool {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return false
	case cerrdefs.IsNotFound(err), cerrdefs.IsUnauthorized(err),
		cerrdefs.IsPermissionDenied(err), cerrdefs.IsInvalidArgument(err),
		cerrdefs.IsNotImplemented(err):
		return false
	}
	return true
}

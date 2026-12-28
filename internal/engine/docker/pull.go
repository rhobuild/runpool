// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package docker

import (
	"context"
	"errors"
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

func pull(ctx context.Context, cli *client.Client, ref string, options client.ImagePullOptions) error {
	for attempt := 1; ; attempt++ {
		err := pullOnce(ctx, cli, ref, options)
		if err == nil || attempt == pullAttempts || !worthPullingAgain(err) {
			return err
		}
		// A select takes either of two that are ready, so a context that ended is
		// asked for before the pause and not in it alone.
		if err := ctx.Err(); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(betweenPulls):
		}
	}
}

// pullOnce waits for the end of a pull, since an error may come in the news of
// its progress, after Docker answered that it goes well.
func pullOnce(ctx context.Context, cli *client.Client, ref string, options client.ImagePullOptions) error {
	news, err := cli.ImagePull(ctx, ref, options)
	if err != nil {
		return err
	}
	defer news.Close()
	return news.Wait(ctx)
}

// worthPullingAgain says whether another try may end in another way. It knows by
// their kind the answers that stay: an image that is not there, a credential that is
// refused, a name that is none, a registry that was asked too often. The rest is tried
// again, since a network that failed comes from Docker as a text of no kind. A refusal
// may come so too: from the image store of containerd, and from the older one while
// Docker has the manifest of an image that was removed. No text is compared to tell the
// two, so that one costs two more tries and 4 s.
func worthPullingAgain(err error) bool {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return false
	case cerrdefs.IsNotFound(err), cerrdefs.IsUnauthorized(err),
		cerrdefs.IsPermissionDenied(err), cerrdefs.IsInvalidArgument(err),
		cerrdefs.IsNotImplemented(err), cerrdefs.IsResourceExhausted(err):
		return false
	}
	return true
}

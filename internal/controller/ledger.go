// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"fmt"
	"time"

	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// AddRunner writes the image of a runner with its place, so what is in force later changes nothing of
// it. The store refuses an image that began to retire since it was looked up, and the next start of
// the scale set looks it up again. It takes a runner of a scale set that is retiring, since the pool
// is told to close that one just after, and it is not retired while it has any.
func (b Book) AddRunner(ctx context.Context, r runners.Runner, room runners.Resources) (added runners.Runner, err error) {
	n := state.NewRunner{Name: r.Name, Purpose: state.Purpose(r.Purpose), ScaleSetID: r.ScaleSetID, Size: state.Resources(r.Size)}
	image := r.Image
	if r.ScaleSetID == 0 {
		n.Profile = r.Profile
	} else if now, there := b.Image(r.Profile); there {
		image = now
	} else {
		return added, fmt.Errorf("%w: its profile has no image in force", runners.ErrOver)
	}
	n.ImageReference, n.ImageDigest = image.Reference, image.Digest
	err = b.keep(ctx, func(tx *state.Tx) error {
		row, err := tx.AddRunner(n, state.Resources(room))
		added = runnerOf(row)
		return err
	})
	return added, err
}

func (b Book) HasImage(profile string) bool {
	_, there := b.Image(profile)
	return there
}

func (b Book) RecordJobsUncounted(ctx context.Context, scaleSetID int64, finishedBefore time.Time) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.RecordJobsUncounted(scaleSetID, finishedBefore) })
}

func (b Book) RecordAssignedJobs(ctx context.Context, scaleSetID int64, n runners.Number) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.RecordAssignedJobs(scaleSetID, n.AssignedJobs, n.CountedAt) })
}

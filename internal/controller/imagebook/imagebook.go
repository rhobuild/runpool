// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package imagebook writes the images of the runners down in the store of the controller. It decides
// nothing, and stands apart so that the tests of internal/runnerimage run over what serves.
package imagebook

import (
	"context"
	"errors"

	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// Book is the store, for internal/runnerimage. Each call is a change of its own.
type Book struct{ Store *state.Store }

var _ runnerimage.Book = Book{}

func (b Book) Images(ctx context.Context) (rows []runnerimage.Row, err error) {
	err = b.Store.View(ctx, func(v *state.View) error {
		images, err := v.Images()
		if err != nil {
			return err
		}
		all, err := v.Runners()
		used := map[runnerimage.ID]bool{}
		for _, r := range all {
			if r.RemovedAt.IsZero() {
				used[runnerimage.ID{Reference: r.ImageReference, Digest: r.ImageDigest}] = true
			}
		}
		for _, i := range images {
			tried := i.StateChangedAt
			if i.LastCheckedAt.After(tried) {
				tried = i.LastCheckedAt
			}
			id := runnerimage.ID{Reference: i.Reference, Digest: i.Digest}
			rows = append(rows, runnerimage.Row{
				ID: id, RunnerVersion: i.RunnerVersion, State: runnerimage.State(i.State), ErrorInfo: runnerimage.ErrorInfo{Code: i.Code, Message: i.Message},
				TriedAt: tried, Passed: !i.CheckPassedAt.IsZero(), StartFailures: i.ConsecutiveStartFailures,
				Preexisting: i.Preexisting, InUse: used[id],
			})
		}
		return err
	})
	return rows, err
}

func (b Book) ProposeImage(ctx context.Context, id runnerimage.ID, preexisting bool) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error {
		return tx.ProposeImage(state.NewImage{Reference: id.Reference, Digest: id.Digest, Preexisting: preexisting})
	})
}

func (b Book) ClaimImage(ctx context.Context, id runnerimage.ID) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.ClaimImage(id.Reference, id.Digest) })
}

func (b Book) PassImage(ctx context.Context, id runnerimage.ID, runnerVersion string) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error {
		return errors.Join(tx.RecordImageCheckPassed(id.Reference, id.Digest, runnerVersion), tx.MakeImageCurrent(id.Reference, id.Digest))
	})
}

func (b Book) MakeImageCurrent(ctx context.Context, id runnerimage.ID) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.MakeImageCurrent(id.Reference, id.Digest) })
}

func (b Book) FailImage(ctx context.Context, id runnerimage.ID, why runnerimage.ErrorInfo) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.FailImage(id.Reference, id.Digest, why.Code, why.Message) })
}

func (b Book) ReturnToPreviousImage(ctx context.Context, failed runnerimage.ID, why runnerimage.ErrorInfo) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error {
		return tx.ReturnToPreviousImage(failed.Reference, failed.Digest, why.Code, why.Message)
	})
}

func (b Book) SetImageError(ctx context.Context, id runnerimage.ID, what runnerimage.ErrorInfo) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.SetImageError(id.Reference, id.Digest, what.Code, what.Message) })
}

func (b Book) ClearImageError(ctx context.Context, id runnerimage.ID) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.ClearImageError(id.Reference, id.Digest) })
}

func (b Book) RetireImages(ctx context.Context, reference string) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.RetireImages(reference) })
}

func (b Book) ForgetImage(ctx context.Context, id runnerimage.ID) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.ForgetImage(id.Reference, id.Digest) })
}

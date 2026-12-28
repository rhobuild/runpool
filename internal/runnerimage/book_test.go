// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage_test

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"github.com/rhobuild/runpool/v2/internal/controller/imagebook"
	. "github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// book is the one that serves, on the store of a machine.
type book struct {
	*statetest.Store
	w   *world
	put time.Duration // how far the clock of the machine was put back since the rows were written
}

func (b *book) real() imagebook.Book { return imagebook.Book{Store: b.Store.Store} }

func (b *book) Images(ctx context.Context) ([]Row, error) {
	rows, err := b.real().Images(ctx)
	for i := range rows {
		rows[i].TriedAt = rows[i].TriedAt.Add(b.put)
	}
	return rows, err
}

func (b *book) ProposeImage(ctx context.Context, id ID, preexisting bool) error {
	return b.w.take(ctx, func(ctx context.Context) error { return b.real().ProposeImage(ctx, id, preexisting) })
}

func (b *book) ClaimImage(ctx context.Context, id ID) error {
	return b.w.take(ctx, func(ctx context.Context) error { return b.real().ClaimImage(ctx, id) })
}

func (b *book) PassImage(ctx context.Context, id ID, runnerVersion string) error {
	return b.w.take(ctx, func(ctx context.Context) error { return b.real().PassImage(ctx, id, runnerVersion) })
}

func (b *book) MakeImageCurrent(ctx context.Context, id ID) error {
	return b.w.take(ctx, func(ctx context.Context) error { return b.real().MakeImageCurrent(ctx, id) })
}

func (b *book) FailImage(ctx context.Context, id ID, why ErrorInfo) error {
	return b.w.take(ctx, func(ctx context.Context) error { return b.real().FailImage(ctx, id, why) })
}

func (b *book) ReturnToPreviousImage(ctx context.Context, failed ID, why ErrorInfo) error {
	return b.w.take(ctx, func(ctx context.Context) error { return b.real().ReturnToPreviousImage(ctx, failed, why) })
}

func (b *book) SetImageError(ctx context.Context, id ID, what ErrorInfo) error {
	return b.w.take(ctx, func(ctx context.Context) error { return b.real().SetImageError(ctx, id, what) })
}

func (b *book) ClearImageError(ctx context.Context, id ID) error {
	return b.w.take(ctx, func(ctx context.Context) error { return b.real().ClearImageError(ctx, id) })
}

func (b *book) RetireImages(ctx context.Context, reference string) error {
	return b.w.take(ctx, func(ctx context.Context) error { return b.real().RetireImages(ctx, reference) })
}

func (b *book) ForgetImage(ctx context.Context, id ID) error {
	return b.w.take(ctx, func(ctx context.Context) error { return b.real().ForgetImage(ctx, id) })
}

// row gives the one of an image by what the test calls it.
func (w *world) row(called string) Row {
	w.Helper()
	rows, err := w.book.Images(w.Context())
	if err != nil {
		w.Fatal(err)
	}
	i := slices.IndexFunc(rows, func(r Row) bool { return w.called(r.Digest) == called })
	if i < 0 {
		w.Fatalf("the book has no image %s", called)
	}
	return rows[i]
}

// loses has the book take the change that brings an image to a state, and its answer get lost. It
// gives whether that came.
func (w *world) loses(called string, state State) (came func() bool) {
	var lost atomic.Bool
	w.taking(func(ctx context.Context, step func(ctx context.Context) error) error {
		err := step(ctx)
		rows, unread := w.book.Images(ctx)
		if err == nil && unread == nil && slices.ContainsFunc(rows, func(r Row) bool { return w.called(r.Digest) == called && r.State == state }) &&
			lost.CompareAndSwap(false, true) {
			return errors.New("the answer was lost")
		}
		return err
	})
	return lost.Load
}

func (w *world) change(do func(tx *state.Tx) error) {
	w.Helper()
	if err := w.book.Update(w.Context(), do); err != nil {
		w.Fatal(err)
	}
}

// begins is a runner in an image, which the machine may have from then on, until the end of it.
func (w *world) begins(in Image) (ends func()) {
	w.Helper()
	var runner state.Runner
	w.change(func(tx *state.Tx) (err error) {
		size := state.Resources{NanoCPUs: 1, MemoryBytes: 1}
		runner, err = tx.AddRunner(state.NewRunner{Name: "a-runner", Purpose: state.ForProbe, Profile: "java",
			ImageReference: in.Reference, ImageDigest: in.Digest, Size: size}, size)
		return err
	})
	return func() {
		w.change(func(tx *state.Tx) error {
			return errors.Join(tx.MarkRunnerFinished(runner.ID, state.End{NoJob: true}), tx.MarkRunnerRemoved(runner.ID))
		})
	}
}

// finishes is a job that finished in an image.
func (w *world) finishes(called string) {
	w.Helper()
	r := w.row(called)
	w.change(func(tx *state.Tx) error { return tx.RecordImageJobFinished(r.Reference, r.Digest) })
}

// fails is of some starts in a row in an image.
func (w *world) fails(called string, starts int) {
	w.Helper()
	r := w.row(called)
	for range starts {
		w.change(func(tx *state.Tx) error { _, err := tx.RecordImageStartFailure(r.Reference, r.Digest); return err })
	}
}

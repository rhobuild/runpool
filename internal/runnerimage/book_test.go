// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// book is the store of a machine, by which the rules of the rows are those that serve.
type book struct {
	*statetest.Store
	w   *world
	put time.Duration // how far the clock of the machine was put back since the rows were written
}

func (b *book) update(ctx context.Context, change func(tx *state.Tx) error) error {
	return b.w.take(ctx, func(ctx context.Context) error { return b.Update(ctx, change) })
}

func (b *book) Images(ctx context.Context) (rows []Row, err error) {
	err = b.View(ctx, func(v *state.View) error {
		images, err := v.Images()
		if err != nil {
			return err
		}
		runners, err := v.Runners()
		used := map[ID]bool{}
		for _, r := range runners {
			if r.RemovedAt.IsZero() {
				used[ID{r.ImageReference, r.ImageDigest}] = true
			}
		}
		for _, i := range images {
			tried := i.StateChangedAt
			if i.LastCheckedAt.After(tried) {
				tried = i.LastCheckedAt
			}
			id := ID{i.Reference, i.Digest}
			rows = append(rows, Row{
				ID: id, RunnerVersion: i.RunnerVersion, State: State(i.State), ErrorInfo: ErrorInfo{i.Code, i.Message},
				TriedAt: tried.Add(b.put), Passed: !i.CheckPassedAt.IsZero(), StartFailures: i.ConsecutiveStartFailures,
				Preexisting: i.Preexisting, InUse: used[id],
			})
		}
		return err
	})
	return rows, err
}

func (b *book) ProposeImage(ctx context.Context, id ID, preexisting bool) error {
	return b.update(ctx, func(tx *state.Tx) error {
		return tx.ProposeImage(state.NewImage{Reference: id.Reference, Digest: id.Digest, Preexisting: preexisting})
	})
}

func (b *book) ClaimImage(ctx context.Context, id ID) error {
	return b.update(ctx, func(tx *state.Tx) error { return tx.ClaimImage(id.Reference, id.Digest) })
}

func (b *book) PassImage(ctx context.Context, id ID, runnerVersion string) error {
	return b.update(ctx, func(tx *state.Tx) error {
		return errors.Join(tx.RecordImageCheckPassed(id.Reference, id.Digest, runnerVersion), tx.MakeImageCurrent(id.Reference, id.Digest))
	})
}

func (b *book) MakeImageCurrent(ctx context.Context, id ID) error {
	return b.update(ctx, func(tx *state.Tx) error { return tx.MakeImageCurrent(id.Reference, id.Digest) })
}

func (b *book) FailImage(ctx context.Context, id ID, why ErrorInfo) error {
	return b.update(ctx, func(tx *state.Tx) error { return tx.FailImage(id.Reference, id.Digest, why.Code, why.Message) })
}

func (b *book) ReturnToPreviousImage(ctx context.Context, failed ID, why ErrorInfo) error {
	return b.update(ctx, func(tx *state.Tx) error {
		return tx.ReturnToPreviousImage(failed.Reference, failed.Digest, why.Code, why.Message)
	})
}

func (b *book) SetImageError(ctx context.Context, id ID, what ErrorInfo) error {
	return b.update(ctx, func(tx *state.Tx) error { return tx.SetImageError(id.Reference, id.Digest, what.Code, what.Message) })
}

func (b *book) ClearImageError(ctx context.Context, id ID) error {
	return b.update(ctx, func(tx *state.Tx) error { return tx.ClearImageError(id.Reference, id.Digest) })
}

func (b *book) RetireImages(ctx context.Context, reference string) error {
	return b.update(ctx, func(tx *state.Tx) error { return tx.RetireImages(reference) })
}

func (b *book) ForgetImage(ctx context.Context, id ID) error {
	return b.update(ctx, func(tx *state.Tx) error { return tx.ForgetImage(id.Reference, id.Digest) })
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

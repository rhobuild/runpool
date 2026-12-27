// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package controller joins what decides over the runners, in internal/runners, to the
// store, to the capsules of this machine and to GitHub. It decides nothing: it says the
// same thing in the words of the other side.
package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// Book is the store, for internal/runners. Each call is a change of its own.
type Book struct{ Store *state.Store }

func (b Book) Ready(ctx context.Context, id int64) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.RunnerReady(id) })
}

func (b Book) Ordered(ctx context.Context, id, number int64, deadline time.Time) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.RunnerOrdered(id, number, deadline) })
}

func (b Book) Busy(ctx context.Context, id int64) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.RunnerBusy(id) })
}

func (b Book) Ended(ctx context.Context, id int64, end runners.End) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.RunnerEnded(id, state.End(end)) })
}

func (b Book) Gone(ctx context.Context, id int64) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.RunnerGone(id) })
}

func (b Book) Left(ctx context.Context, id int64) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.RunnerLeft(id) })
}

func (b Book) StartFailed(ctx context.Context, set int64, wait time.Duration) error {
	return b.keep(ctx, func(tx *state.Tx) error { _, err := tx.StartFailed(set, wait); return err })
}

func (b Book) StartWorked(ctx context.Context, set int64) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.StartWorked(set) })
}

// keep makes a change, and says which refusal would come each time.
func (b Book) keep(ctx context.Context, change func(*state.Tx) error) error {
	err := b.Store.Update(ctx, change)
	if errors.Is(err, state.ErrNotFound) || errors.Is(err, state.ErrWrongState) {
		return fmt.Errorf("%w: %w", runners.ErrOver, err)
	}
	return err
}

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

func (b Book) MarkRunnerProvisioned(ctx context.Context, id int64) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.MarkRunnerProvisioned(id) })
}

func (b Book) MarkRunnerRegistered(ctx context.Context, id, githubID int64, stopDueAt time.Time) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.MarkRunnerRegistered(id, githubID, stopDueAt) })
}

func (b Book) RecordRunnerBusy(ctx context.Context, id int64, at time.Time) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.RecordRunnerBusy(id, at) })
}

func (b Book) MarkRunnerFinished(ctx context.Context, id int64, end runners.End) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.MarkRunnerFinished(id, state.End(end)) })
}

func (b Book) MarkRunnerRemoved(ctx context.Context, id int64) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.MarkRunnerRemoved(id) })
}

func (b Book) RecordRunnerAbsent(ctx context.Context, id int64) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.RecordRunnerAbsent(id) })
}

func (b Book) RecordStartFailure(ctx context.Context, scaleSetID int64, wait time.Duration) error {
	return b.keep(ctx, func(tx *state.Tx) error { _, err := tx.RecordStartFailure(scaleSetID, wait); return err })
}

func (b Book) RecordStart(ctx context.Context, scaleSetID int64) error {
	return b.keep(ctx, func(tx *state.Tx) error { return tx.RecordStart(scaleSetID) })
}

func (b Book) Runners(ctx context.Context) (all []runners.Runner, err error) {
	err = b.Store.View(ctx, func(v *state.View) error {
		rows, err := v.Runners()
		for _, r := range rows {
			all = append(all, runnerOf(r))
		}
		return err
	})
	return all, err
}

func runnerOf(r state.Runner) runners.Runner {
	return runners.Runner{
		ID: r.ID, Name: r.Name, ScaleSetID: r.ScaleSetID, Profile: r.Profile, Size: runners.Resources(r.Size),
		Purpose: runners.Purpose(r.Purpose), State: runners.State(r.State), GitHubID: r.GitHubID,
		RegisteredAt: r.RegisteredAt, FirstBusyAt: r.FirstBusyAt, FinishedAt: r.FinishedAt, StopDueAt: r.StopDueAt,
		AbsentAtGitHubSince: r.AbsentAtGitHubSince, AbsentFromAssignedJobsSince: r.AbsentFromAssignedJobsSince,
	}
}

// keep makes a change, and says which refusal would come each time.
func (b Book) keep(ctx context.Context, change func(*state.Tx) error) error {
	err := b.Store.Update(ctx, change)
	if errors.Is(err, state.ErrNotFound) || errors.Is(err, state.ErrWrongState) {
		return fmt.Errorf("%w: %w", runners.ErrOver, err)
	}
	return err
}

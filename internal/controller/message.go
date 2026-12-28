// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/controller/listen"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// Messages is the store, for whoever listens to the scale sets at GitHub.
type Messages struct{ Store *state.Store }

// Keep writes down what a message says of a set, in one change: with the number of its jobs and
// without the ends that made it, or the other way round, the next controller would count wrongly.
// What the store refuses of it by an error of its own stops nothing else, and is given once
// the rest is kept. A message with no number leaves the last one.
func (m Messages) Keep(ctx context.Context, scaleSetID int64, u githubactions.Update) error {
	heard := time.Now() // The store may take a while.
	var refused []error
	if err := m.Store.Update(ctx, func(tx *state.Tx) error {
		refused = write(tx, scaleSetID, u, heard)
		return nil // An error of SQLite has ended the change by itself.
	}); err != nil {
		return fmt.Errorf("write down what GitHub says: %w", err)
	}
	return errors.Join(refused...)
}

func write(tx *state.Tx, scaleSetID int64, u githubactions.Update, heard time.Time) (refused []error) {
	keep := func(err error) {
		if err != nil {
			refused = append(refused, fmt.Errorf("write down a part of what GitHub says: %w", err))
		}
	}
	if u.Counted {
		keep(tx.RecordAssignedJobs(scaleSetID, u.Assigned, heard))
	}
	for _, j := range slices.Concat(u.Started, u.Completed) {
		keep(tx.RecordRequestedLabels(scaleSetID, j.Labels, j.Queued))
	}
	for _, j := range u.Started {
		keep(known(tx.RecordJobStarted(scaleSetID, j.Runner, jobOf(j))))
	}
	for _, j := range u.Completed {
		// One that was taken back before it ran comes as completed too, and one with no time of its
		// end is held for that, which no suite measures. Its runner waits for another job, and is
		// not to be stopped.
		if !j.Finished.IsZero() {
			keep(known(tx.RecordJobCompleted(scaleSetID, j.Runner, jobOf(j))))
		}
	}
	return refused
}

// known passes over a runner that the store does not have. A job that no runner had names none, and
// GitHub may tell of one that was forgotten since.
func known(err error) error {
	if errors.Is(err, state.ErrNotFound) {
		return nil
	}
	return err
}

func jobOf(j githubactions.Job) state.Job {
	return state.Job{Repository: strings.Trim(j.Owner+"/"+j.Repository, "/"), Name: j.Name, RunID: j.Run, Labels: j.Labels, Result: j.Result}
}

// Beat keeps what a pass says of the session of a set: when GitHub last answered, and what is wrong
// until a pass is answered with nothing wrong. One that says neither, as an opening, changes nothing.
func (m Messages) Beat(ctx context.Context, scaleSetID int64, p listen.Pass) error {
	if !p.Heard && p.Failed == nil {
		return nil
	}
	if err := m.Store.Update(ctx, func(tx *state.Tx) error {
		if p.Heard {
			if err := tx.RecordContact(scaleSetID); err != nil {
				return err
			}
		}
		if p.Failed != nil {
			return tx.SetSessionError(scaleSetID, p.Failed.Error())
		}
		return tx.ClearSessionError(scaleSetID)
	}); err != nil {
		return fmt.Errorf("write down how a session goes: %w", err)
	}
	return nil
}

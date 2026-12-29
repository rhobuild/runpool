// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"time"

	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// shows is how long a runner has to show how it goes once its scale set may start it: some minutes
// to begin, and what GitHub takes to answer. When none did, no job waits for one.
const shows = 5 * time.Minute

// provision writes that a runner is provisioned, and that its start went well. As with finish, what
// a step says of the scale set and of the image is in the change of the step: they are never told of
// a runner that has not made it, nor twice of one that is told of it again.
func provision(tx *state.Tx, id int64) error {
	before, err := tx.Runner(id)
	if err != nil {
		return err
	}
	if err := tx.MarkRunnerProvisioned(id); err != nil || before.State != state.RunnerCreating {
		return err
	}
	return startedWell(tx, before)
}

// finish writes how a runner finished, and what that says of its scale set and of its image.
func finish(tx *state.Tx, id int64, end runners.End) error {
	before, err := tx.Runner(id)
	if err != nil {
		return err
	}
	if err := tx.MarkRunnerFinished(id, state.End{At: end.At, ExitCode: end.ExitCode, StopReason: end.StopReason, NoJob: end.NoJob}); err != nil {
		return err
	}
	if before.State == state.RunnerFinished {
		return nil
	}
	if end.Failed != nil {
		return startFailed(tx, before, *end.Failed)
	}
	if end.Started && before.State == state.RunnerCreating { // The store refused to have it as provisioned.
		if err := startedWell(tx, before); err != nil {
			return err
		}
	}
	switch {
	case end.Vain != nil && end.Vain.Wait >= tries:
		return nil // GitHub asks to wait, by the credential, and whoever keeps the scale sets says so.
	case end.Vain != nil:
		return tx.SetRunnerError(before.ScaleSetID, end.Vain.Why, end.Vain.Wait+shows)
	case end.StopReason == runners.ScaledDown && before.State == state.RunnerRegistered:
		return tx.ClearRunnerError(before.ScaleSetID)
	case !before.FirstBusyAt.IsZero() && end.StopReason == "" && end.ExitCode != nil && *end.ExitCode == 0:
		return tx.RecordImageJobFinished(before.ImageReference, before.ImageDigest)
	}
	return nil
}

// busy writes that a runner has a job, so those of its scale set work.
func busy(tx *state.Tx, id int64, at time.Time) error {
	if err := tx.RecordRunnerBusy(id, at); err != nil {
		return err
	}
	r, err := tx.Runner(id)
	if err != nil {
		return err
	}
	return tx.ClearRunnerError(r.ScaleSetID)
}

func startedWell(tx *state.Tx, r state.Runner) error {
	if err := tx.RecordStart(r.ScaleSetID); err != nil {
		return err
	}
	return tx.RecordImageStart(r.ImageReference, r.ImageDigest)
}

// startFailed counts a start that failed. How many the image has by now is for whoever keeps the
// images, who reads it in its row.
func startFailed(tx *state.Tx, r state.Runner, f runners.StartFailure) error {
	if _, err := tx.RecordStartFailure(r.ScaleSetID, f.Wait); err != nil || !f.OfImage {
		return err
	}
	_, err := tx.RecordImageStartFailure(r.ImageReference, r.ImageDigest)
	return err
}

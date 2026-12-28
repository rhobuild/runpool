// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// End is how a runner finished.
type End struct {
	At         time.Time // when it was seen to finish, or zero for now
	ExitCode   *int      // nil when it is not known
	StopReason string    // why Runpool stopped it, when it did
	// NoJob is of one that was listened to all its life and never said that it
	// has a job. Any other may have had one, which GitHub may still count.
	NoJob bool
}

// MarkRunnerProvisioned is of a runner whose containers are there. GitHub is asked
// for it after, by its name.
func (tx *Tx) MarkRunnerProvisioned(id int64) error {
	return tx.moveRunner(id, RunnerProvisioned, func(row *sqlitedb.Runner) { row.ProvisionedAt = stamp(tx.now) }, RunnerCreating)
}

// MarkRunnerRegistered comes before the credential of a runner leaves, with the id
// that GitHub gave the runner and the moment at which it is stopped. A credential
// leaves once, so a second call is refused.
func (tx *Tx) MarkRunnerRegistered(id, githubID int64, stopDueAt time.Time) error {
	if githubID < 1 {
		return errors.New("a runner has no id of GitHub, so nothing says that it is there")
	}
	if !stopDueAt.After(tx.now) {
		return fmt.Errorf("a runner that is to be stopped at %s is over before its credential leaves", stopDueAt)
	}
	row, err := tx.runnerIn(id, RunnerProvisioned)
	if err != nil {
		return err
	}
	if Purpose(row.Purpose) == ForProbe {
		return fmt.Errorf("%w: the runner %s is a probe, which is never registered", ErrWrongState, row.Name)
	}
	row.State, row.RegisteredAt, row.StopDueAt, row.GitHubID = string(RunnerRegistered), stamp(tx.now), stamp(stopDueAt), githubID
	return tx.saveRunner(row)
}

// RecordRunnerBusy keeps when a runner first said that it has a job, which may be a while
// ago for a store that refused it until now. Before it is registered it can have none.
func (tx *Tx) RecordRunnerBusy(id int64, at time.Time) error {
	return tx.changeRunner(id, func(row *sqlitedb.Runner) { row.FirstBusyAt = cmp.Or(row.FirstBusyAt, stamp(at)) }, RunnerRegistered)
}

// MarkRunnerFinished keeps how a runner finished. One that cannot have had a job is
// in no count of GitHub, and one that GitHub was never asked for is not there, so
// nothing more is waited for.
func (tx *Tx) MarkRunnerFinished(id int64, end End) error {
	at := cmp.Or(stamp(end.At), stamp(tx.now))
	return tx.moveRunner(id, RunnerFinished, func(row *sqlitedb.Runner) {
		if RunnerState(row.State) == RunnerCreating || Purpose(row.Purpose) == ForProbe {
			row.AbsentAtGitHubSince = at
		}
		if row.RegisteredAt == 0 || end.NoJob && !hadJob(*row) {
			row.AbsentFromAssignedJobsSince = at
		}
		row.FinishedAt, row.StopReason = at, cut(end.StopReason)
		if end.ExitCode != nil {
			row.ExitCode = sql.NullInt64{Int64: int64(*end.ExitCode), Valid: true}
		}
	}, RunnerCreating, RunnerProvisioned, RunnerRegistered)
}

// hadJob says whether a runner or GitHub ever said that it has a job.
func hadJob(row sqlitedb.Runner) bool { return row.FirstBusyAt != 0 || row.JobJSON != "{}" }

// MarkRunnerRemoved frees the place of a runner and its cache volume, once its
// containers are no more.
func (tx *Tx) MarkRunnerRemoved(id int64) error {
	if err := tx.moveRunner(id, RunnerRemoved, func(row *sqlitedb.Runner) { row.RemovedAt = stamp(tx.now) }, RunnerFinished); err != nil {
		return err
	}
	return tx.q.ReturnVolume(tx.ctx, sqlitedb.ReturnVolumeParams{LastUsedAt: stamp(tx.now), RunnerID: key(id)})
}

// RecordRunnerAbsent keeps that GitHub has no such runner. No step of a runner waits
// for it, or a GitHub that does not answer would hold the place of a job that ended.
func (tx *Tx) RecordRunnerAbsent(id int64) error {
	return tx.changeRunner(id, func(row *sqlitedb.Runner) { row.AbsentAtGitHubSince = tx.since(row.AbsentAtGitHubSince) },
		RunnerRegistered, RunnerFinished, RunnerRemoved)
}

// SetGatewayError says why the gateway of a runner could not be brought up to
// date, and since when it is not. That moment comes before the first failure is
// known, and the next controller goes on from it.
func (tx *Tx) SetGatewayError(id int64, why string, since time.Time) error {
	if why == "" || since.IsZero() {
		return errors.New("a gateway that failed gives no reason or no moment, so nobody could tell it from a good one")
	}
	return tx.changeRunner(id, func(row *sqlitedb.Runner) {
		row.GatewayError, row.GatewayErrorSince = cut(why), stamp(since)
	}, RunnerCreating, RunnerProvisioned, RunnerRegistered)
}

// ClearGatewayError ends what SetGatewayError said.
func (tx *Tx) ClearGatewayError(id int64) error {
	return tx.changeRunner(id, func(row *sqlitedb.Runner) { row.GatewayError, row.GatewayErrorSince = "", 0 },
		RunnerCreating, RunnerProvisioned, RunnerRegistered)
}

// moveRunner takes a runner to a state from one of others. One that is there
// already stays as it is, since what saw the step may see it again.
func (tx *Tx) moveRunner(id int64, to RunnerState, change func(*sqlitedb.Runner), from ...RunnerState) error {
	row, err := tx.runnerIn(id, append(from, to)...)
	if err != nil || RunnerState(row.State) == to {
		return err
	}
	change(&row)
	row.State = string(to)
	return tx.saveRunner(row)
}

// changeRunner writes what change makes of a runner, which has to be in one of
// some states and stays in it.
func (tx *Tx) changeRunner(id int64, change func(*sqlitedb.Runner), states ...RunnerState) error {
	row, err := tx.runnerIn(id, states...)
	if err != nil {
		return err
	}
	change(&row)
	return tx.saveRunner(row)
}

func (tx *Tx) runnerIn(id int64, states ...RunnerState) (sqlitedb.Runner, error) {
	row, err := tx.q.Runner(tx.ctx, id)
	if err != nil {
		return row, runnerError(id, err)
	}
	if !slices.Contains(states, RunnerState(row.State)) {
		return row, fmt.Errorf("%w: the runner %s is %s", ErrWrongState, row.Name, row.State)
	}
	return row, nil
}

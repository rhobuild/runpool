// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// End is how a runner ended.
type End struct {
	Exit    *int   // the code, or nil when nobody saw it
	Outcome string // why, when it did not end by itself
	// NoJob is of one that was listened to all its life and never said that it
	// has a job. Any other may have had one, which GitHub's number still has.
	NoJob bool
}

// RunnerReady is of a runner whose containers are there. GitHub is asked for it
// after, by its name.
func (tx *Tx) RunnerReady(id int64) error {
	return tx.moveRunner(id, RunnerReady, func(row *sqlitedb.Runner) { row.ReadyAt = stamp(tx.now) }, RunnerCreating)
}

// RunnerOrdered comes before the order leaves, with the number that GitHub gave
// the runner and the moment that ends it. An order leaves once, so a second call
// is refused.
func (tx *Tx) RunnerOrdered(id, number int64, deadline time.Time) error {
	if number < 1 {
		return errors.New("a runner has no number, so nothing says that GitHub has it")
	}
	if !deadline.After(tx.now) {
		return fmt.Errorf("an order that ends at %s is over before it leaves", deadline)
	}
	row, err := tx.runnerIn(id, RunnerReady)
	if err != nil {
		return err
	}
	if Purpose(row.Purpose) == ForProof {
		return fmt.Errorf("%w: the runner %s is a proof, which gets no order", ErrWrongState, row.Name)
	}
	row.State, row.OrderedAt, row.DeadlineAt, row.RunnerNumber = string(RunnerOrdered), stamp(tx.now), stamp(deadline), number
	return tx.saveRunner(row)
}

// RunnerBusy keeps when a runner first said that it has a job. Before its order
// it can have none.
func (tx *Tx) RunnerBusy(id int64) error {
	return tx.changeRunner(id, func(row *sqlitedb.Runner) { row.BusyAt = tx.since(row.BusyAt) }, RunnerOrdered)
}

// RunnerEnded keeps how a runner ended. One that cannot have had a job is in no
// number of GitHub, and one that GitHub was never asked for is not there, so
// nothing more is waited for.
func (tx *Tx) RunnerEnded(id int64, end End) error {
	return tx.moveRunner(id, RunnerEnded, func(row *sqlitedb.Runner) {
		if RunnerState(row.State) == RunnerCreating || Purpose(row.Purpose) == ForProof {
			row.LeftAt = stamp(tx.now)
		}
		if row.OrderedAt == 0 || end.NoJob && !hadJob(*row) {
			row.SettledAt = stamp(tx.now)
		}
		row.EndedAt, row.Outcome = stamp(tx.now), cut(end.Outcome)
		if end.Exit != nil {
			row.ExitCode = sql.NullInt64{Int64: int64(*end.Exit), Valid: true}
		}
	}, RunnerCreating, RunnerReady, RunnerOrdered)
}

// hadJob says whether a runner or GitHub ever said that it has a job.
func hadJob(row sqlitedb.Runner) bool { return row.BusyAt != 0 || row.JobJSON != "{}" }

// RunnerGone frees the place of a runner and its cache volume, once its containers
// are no more.
func (tx *Tx) RunnerGone(id int64) error {
	if err := tx.moveRunner(id, RunnerGone, func(row *sqlitedb.Runner) { row.GoneAt = stamp(tx.now) }, RunnerEnded); err != nil {
		return err
	}
	return tx.q.ReturnVolume(tx.ctx, sqlitedb.ReturnVolumeParams{UsedAt: stamp(tx.now), Runner: id})
}

// RunnerLeft keeps that GitHub has no such runner any more. No step of a runner
// waits for it, or a GitHub that does not answer would hold the place of a job
// that ended.
func (tx *Tx) RunnerLeft(id int64) error {
	return tx.changeRunner(id, func(row *sqlitedb.Runner) { row.LeftAt = tx.since(row.LeftAt) },
		RunnerOrdered, RunnerEnded, RunnerGone)
}

// GatewayFailed says why the gateway of a runner could not be brought up to
// date. The moment of the first failure stays, also after a restart.
func (tx *Tx) GatewayFailed(id int64, why string) error {
	if why == "" {
		return errors.New("a gateway that failed gives no reason, so nobody could tell it from a good one")
	}
	return tx.changeRunner(id, func(row *sqlitedb.Runner) {
		row.GatewayError, row.GatewaySince = cut(why), tx.since(row.GatewaySince)
	}, RunnerCreating, RunnerReady, RunnerOrdered)
}

// GatewayMended ends what GatewayFailed said.
func (tx *Tx) GatewayMended(id int64) error {
	return tx.changeRunner(id, func(row *sqlitedb.Runner) { row.GatewayError, row.GatewaySince = "", 0 },
		RunnerCreating, RunnerReady, RunnerOrdered)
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

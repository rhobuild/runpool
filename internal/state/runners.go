// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// NewRunner is a runner that is about to be made.
type NewRunner struct {
	Name    string // which GitHub has it by too
	Purpose Purpose
	Set     int64 // the row of its scale set, or 0 for a proof that is of none
	Profile string
	Image   string // the digest
	Size    Size   // all that it takes of the machine
}

// Runner is one runner, from before its containers are made. A time is zero
// until its step.
type Runner struct {
	ID      int64 // which no other runner ever has
	Name    string
	Purpose Purpose
	Set     int64 // 0 for a proof that is of none, and once its set is deleted
	Profile string
	Image   string
	Size    Size

	State    RunnerState
	Created  time.Time
	Ready    time.Time
	Ordered  time.Time
	Deadline time.Time // when its order ends, whatever its job does
	Busy     time.Time // when it first said that it has a job
	Ended    time.Time
	Gone     time.Time

	Number  int64     // GitHub's own of it, or 0 until it gave one
	Settled time.Time // since when no number of its set has its job
	Left    time.Time // since when GitHub has no such runner

	Exit    *int   // the code of its end, or nil while nobody has seen it
	Outcome string // why it ended, when it did not do so by itself

	GatewayError string // why its gateway could not be brought up to date
	GatewaySince time.Time

	Job Job
}

// Purpose is what a runner is for.
type Purpose string

const (
	ForJob   Purpose = "job"   // to take one job of its scale set
	ForProof Purpose = "proof" // to show whether one starts. It gets no order
)

// RunnerState is how far a runner is in its life. It only moves forward.
type RunnerState string

const (
	RunnerCreating RunnerState = "creating" // GitHub has not been asked for it
	RunnerReady    RunnerState = "ready"    // GitHub may have it, by its name
	RunnerOrdered  RunnerState = "ordered"  // it may take a job at any moment, or has it
	RunnerEnded    RunnerState = "ended"    // its containers are still there
	RunnerGone     RunnerState = "gone"     // and now they are not
)

// Runners gives the runners that are not over, the oldest first: each that is not
// gone, that GitHub may still have, or whose job may still be in its number.
func (v *View) Runners() ([]Runner, error) {
	rows, err := v.q.OpenRunners(v.ctx)
	if err != nil {
		return nil, err
	}
	runners := make([]Runner, len(rows))
	for i, row := range rows {
		if runners[i], err = runnerOf(row); err != nil {
			return nil, err
		}
	}
	return runners, nil
}

func runnerOf(row sqlitedb.Runner) (Runner, error) {
	r := Runner{
		ID: row.ID, Name: row.Name, Purpose: Purpose(row.Purpose), Set: row.ScaleSet.Int64,
		Profile: row.Profile, Image: row.Image, Size: Size{CPU: row.CPU, Memory: row.Memory, Swap: row.Swap},
		State: RunnerState(row.State), Created: moment(row.CreatedAt), Ready: moment(row.ReadyAt),
		Ordered: moment(row.OrderedAt), Deadline: moment(row.DeadlineAt), Busy: moment(row.BusyAt),
		Ended: moment(row.EndedAt), Gone: moment(row.GoneAt),
		Number: row.RunnerNumber, Settled: moment(row.SettledAt), Left: moment(row.LeftAt),
		Outcome: row.Outcome, GatewayError: row.GatewayError, GatewaySince: moment(row.GatewaySince),
	}
	if row.ExitCode.Valid {
		code := int(row.ExitCode.Int64)
		r.Exit = &code
	}
	if err := decode("job_json", row.JobJSON, &r.Job); err != nil {
		return Runner{}, fmt.Errorf("the runner %s: %w", row.Name, err)
	}
	return r, nil
}

// AddRunner gives a runner its place on the machine, which is its row, until it
// is gone. The room is what all of them may take together. When it does not fit
// the error is ErrNoRoom.
func (tx *Tx) AddRunner(n NewRunner, room Size) (Runner, error) {
	if n.Name == "" || n.Profile == "" || n.Image == "" {
		return Runner{}, fmt.Errorf("a runner has no name, no profile or no image: %+v", n)
	}
	if n.Size.CPU <= 0 || n.Size.Memory <= 0 || n.Size.Swap < 0 {
		return Runner{}, fmt.Errorf("a runner of the size %+v takes no place, so nothing would hold it to the room", n.Size)
	}
	if n.Set != 0 || n.Purpose != ForProof {
		if _, err := tx.set(n.Set); err != nil {
			return Runner{}, err
		}
	}
	taken, err := tx.q.Taken(tx.ctx)
	if err != nil {
		return Runner{}, err
	}
	if !fits(n.Size, Size(taken), room) {
		return Runner{}, fmt.Errorf("%w: it takes %+v, the others %+v, and all may take %+v", ErrNoRoom, n.Size, Size(taken), room)
	}
	number, err := tx.q.NextRunner(tx.ctx)
	if err != nil {
		return Runner{}, err
	}
	row, err := tx.q.AddRunner(tx.ctx, sqlitedb.AddRunnerParams{
		ID: number, Name: n.Name, Purpose: string(n.Purpose), ScaleSet: inSet(n.Set), Profile: n.Profile, Image: n.Image,
		CPU: n.Size.CPU, Memory: n.Size.Memory, Swap: n.Size.Swap, CreatedAt: stamp(tx.now)})
	if err != nil {
		return Runner{}, err
	}
	return runnerOf(row)
}

// fits passes over a part of the machine that a size does not ask for, since
// there may be less than none of it left.
func fits(size, taken, room Size) bool {
	for _, part := range [...]struct{ takes, taken, room int64 }{
		{size.CPU, taken.CPU, room.CPU}, {size.Memory, taken.Memory, room.Memory}, {size.Swap, taken.Swap, room.Swap},
	} {
		if part.takes > 0 && part.takes > part.room-part.taken {
			return false
		}
	}
	return true
}

// inSet is a set in the row of a runner, where 0 is none.
func inSet(id int64) sql.NullInt64 { return sql.NullInt64{Int64: id, Valid: id != 0} }

// runnerError is that of a query for one runner, by its row or by its name.
func runnerError(which any, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: the runner %v", ErrNotFound, which)
	}
	return err
}

func (tx *Tx) saveRunner(row sqlitedb.Runner) error {
	return tx.q.SaveRunner(tx.ctx, sqlitedb.SaveRunnerParams(row))
}

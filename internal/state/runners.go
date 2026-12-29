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
	Name           string // which GitHub has it by too
	Purpose        Purpose
	ScaleSetID     int64  // the row of its scale set, or 0 for a probe that is of none
	Profile        string // of a probe that is of no set, and empty for any other, which has that of its set
	ImageReference string
	ImageDigest    string
	Size           Resources // all that it takes of the machine
}

// Runner is one runner, from before its containers are made. A time is zero
// until its step.
type Runner struct {
	ID         int64 // which no other runner ever has
	Name       string
	Purpose    Purpose
	ScaleSetID int64 // the row of its scale set, which may be retired by now, or 0 as in NewRunner
	Profile    string
	Size       Resources

	ImageReference string
	ImageDigest    string
	RunnerVersion  string // that its image was known to have as it began, or none

	State         RunnerState
	CreatedAt     time.Time
	ProvisionedAt time.Time
	RegisteredAt  time.Time
	StopDueAt     time.Time // when it is stopped, whatever its job does
	FirstBusyAt   time.Time // when it first said that it has a job
	FinishedAt    time.Time
	RemovedAt     time.Time

	GitHubID                    int64     // 0 until GitHub gave one
	AbsentFromAssignedJobsSince time.Time // since when the assigned jobs of its set, which GitHub counts, have none of it
	AbsentAtGitHubSince         time.Time // since when GitHub has no such runner

	ExitCode   *int   // nil while it is not known
	StopReason string // why Runpool stopped it, when it did

	GatewayError      string // why its gateway is without the networks of the machine, or why it is gone
	GatewayErrorSince time.Time

	Job Job
}

// Purpose is what a runner is for.
type Purpose string

const (
	ForJob   Purpose = "job"   // to take one job of its scale set
	ForProbe Purpose = "probe" // to see whether one starts. It is never registered
)

// RunnerState is how far a runner is in its life. It only moves forward.
type RunnerState string

const (
	RunnerCreating    RunnerState = "creating"    // GitHub has not been asked for it
	RunnerProvisioned RunnerState = "provisioned" // GitHub may have it, by its name
	RunnerRegistered  RunnerState = "registered"  // it may take a job at any moment, or has it
	RunnerFinished    RunnerState = "finished"    // the machine may still have something of it
	RunnerRemoved     RunnerState = "removed"     // and now it has nothing
)

// Runners gives the runners that are not over, the oldest first: each that is not
// removed, that GitHub may still have, or whose job it may still count.
func (v *View) Runners() ([]Runner, error) {
	return runnersOf(v.q.OpenRunners(v.ctx))
}

// Runner gives one runner by its row, whether it is over or not.
func (v *View) Runner(id int64) (Runner, error) {
	row, err := v.q.Runner(v.ctx, id)
	if err != nil {
		return Runner{}, runnerError(id, err)
	}
	return runnerOf(row)
}

func runnersOf(rows []sqlitedb.Runner, err error) ([]Runner, error) {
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
		ID: row.ID, Name: row.Name, Purpose: Purpose(row.Purpose), ScaleSetID: row.ScaleSetID.Int64, Profile: row.Profile,
		Size:           Resources{NanoCPUs: row.NanoCPUs, MemoryBytes: row.MemoryBytes, SwapBytes: row.SwapBytes},
		ImageReference: row.ImageReference, ImageDigest: row.ImageDigest, RunnerVersion: row.RunnerVersion,
		State: RunnerState(row.State), CreatedAt: moment(row.CreatedAt), ProvisionedAt: moment(row.ProvisionedAt),
		RegisteredAt: moment(row.RegisteredAt), StopDueAt: moment(row.StopDueAt), FirstBusyAt: moment(row.FirstBusyAt),
		FinishedAt: moment(row.FinishedAt), RemovedAt: moment(row.RemovedAt),
		GitHubID: row.GitHubID, AbsentFromAssignedJobsSince: moment(row.AbsentFromAssignedJobsSince),
		AbsentAtGitHubSince: moment(row.AbsentAtGitHubSince), StopReason: row.StopReason,
		GatewayError: row.GatewayError, GatewayErrorSince: moment(row.GatewayErrorSince),
	}
	if row.ExitCode.Valid {
		code := int(row.ExitCode.Int64)
		r.ExitCode = &code
	}
	if err := decode("job_json", row.JobJSON, &r.Job); err != nil {
		return Runner{}, fmt.Errorf("the runner %s: %w", row.Name, err)
	}
	return r, nil
}

// AddRunner gives a runner its place on the machine, which is its row, until it
// is removed. The room is what all of them may take together. When it does not fit
// the error is ErrNoRoom. Its image is one that the store has and that is not
// retiring, or whoever removes those would take it away from a runner. Only a probe
// is in a candidate, since no job is to be the first to find out that it does not work.
func (tx *Tx) AddRunner(n NewRunner, room Resources) (Runner, error) {
	if n.Name == "" || n.Purpose != ForJob && n.Purpose != ForProbe {
		return Runner{}, fmt.Errorf("a runner has no name, or is neither for a job nor for a probe: %+v", n)
	}
	if n.Size.NanoCPUs <= 0 || n.Size.MemoryBytes <= 0 || n.Size.SwapBytes < 0 {
		return Runner{}, fmt.Errorf("a runner of the size %+v takes no place, so nothing would hold it to the room", n.Size)
	}
	profile, err := tx.profileOf(n)
	if err != nil {
		return Runner{}, err
	}
	states := []ImageState{ImageCurrent, ImagePrevious, ImageFailed}
	if n.Purpose == ForProbe {
		states = append(states, ImageCandidate)
	}
	image, err := tx.image(n.ImageReference, n.ImageDigest, states...)
	if err != nil {
		return Runner{}, err
	}
	switch _, err := tx.q.RunnerNamed(tx.ctx, n.Name); {
	case err == nil:
		return Runner{}, fmt.Errorf("another runner has the name %s", n.Name)
	case !errors.Is(err, sql.ErrNoRows):
		return Runner{}, err
	}
	taken, err := tx.q.TakenResources(tx.ctx)
	if err != nil {
		return Runner{}, err
	}
	if !fits(n.Size, Resources(taken), room) {
		return Runner{}, fmt.Errorf("%w: it takes %+v, the others %+v, and all may take %+v", ErrNoRoom, n.Size, Resources(taken), room)
	}
	id, err := tx.q.NextRunnerID(tx.ctx)
	if err != nil {
		return Runner{}, err
	}
	row, err := tx.q.AddRunner(tx.ctx, sqlitedb.AddRunnerParams{
		ID: id, Name: n.Name, Purpose: string(n.Purpose), ScaleSetID: key(n.ScaleSetID), Profile: profile,
		ImageReference: image.Reference, ImageDigest: image.Digest, RunnerVersion: image.RunnerVersion,
		NanoCPUs: n.Size.NanoCPUs, MemoryBytes: n.Size.MemoryBytes, SwapBytes: n.Size.SwapBytes, CreatedAt: stamp(tx.now)})
	if err != nil {
		return Runner{}, err
	}
	return runnerOf(row)
}

// profileOf gives the profile of a new runner. That of a set has one source, so
// nobody says it again.
func (tx *Tx) profileOf(n NewRunner) (string, error) {
	if n.ScaleSetID == 0 && n.Purpose == ForProbe {
		if n.Profile == "" {
			return "", fmt.Errorf("the probe %s is of no scale set, and nobody says its profile", n.Name)
		}
		return n.Profile, nil
	}
	set, err := tx.scaleSet(n.ScaleSetID)
	if err != nil {
		return "", err
	}
	if n.Profile != "" {
		return "", fmt.Errorf("the runner %s has the profile of its scale set %s, and is given one beside it", n.Name, set.Name)
	}
	return set.Profile, nil
}

// fits passes over a part of the machine that a size does not ask for, since
// there may be less than none of it left.
func fits(size, taken, room Resources) bool {
	for _, part := range [...]struct{ takes, taken, room int64 }{
		{size.NanoCPUs, taken.NanoCPUs, room.NanoCPUs}, {size.MemoryBytes, taken.MemoryBytes, room.MemoryBytes},
		{size.SwapBytes, taken.SwapBytes, room.SwapBytes},
	} {
		if part.takes > 0 && part.takes > part.room-part.taken {
			return false
		}
	}
	return true
}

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

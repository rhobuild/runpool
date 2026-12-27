// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// Volume is a cache volume: what the jobs of one repository leave for those that
// come after them. The engine has it by its name.
type Volume struct {
	Name       string    // which no other volume ever has
	Target     Target    // always a repository
	RunnerID   int64     // the row of the runner that has it, or 0 while it is free
	LastUsedAt time.Time // when a runner last took it or gave it back
	Retiring   bool      // it is given to nobody any more, and the engine may still have it

	SizeBytes  int64 // when it was last measured
	MeasuredAt time.Time
}

// Volumes gives every cache volume, the one that nobody used for longest first.
func (v *View) Volumes() ([]Volume, error) {
	rows, err := v.q.Volumes(v.ctx)
	if err != nil {
		return nil, err
	}
	volumes := make([]Volume, len(rows))
	for i, row := range rows {
		volumes[i] = Volume{
			Name: row.Name, RunnerID: row.RunnerID, LastUsedAt: moment(row.LastUsedAt), Retiring: row.Retiring != 0,
			Target:    Target{Server: row.Server, Scope: address.Repository, GitHubID: row.TargetGitHubID, URL: row.URL},
			SizeBytes: row.SizeBytes, MeasuredAt: moment(row.MeasuredAt),
		}
	}
	return volumes, nil
}

// TakeVolume gives a runner a cache volume of the repository of its scale set, for
// itself alone until it is removed: the free one that was used last, or a new one
// when none is free. It comes before the engine makes the volume, so that there is
// none there whose row was lost.
func (tx *Tx) TakeVolume(runnerID int64) (name string, err error) {
	taker, err := tx.runnerIn(runnerID, RunnerCreating)
	if err != nil {
		return "", err
	}
	set, err := tx.scaleSet(taker.ScaleSetID)
	if err != nil {
		return "", err
	}
	if address.Scope(set.Scope) != address.Repository {
		return "", fmt.Errorf("a cache volume is of one repository, and the scale set %s serves an %s", set.Name, set.Scope)
	}
	name, err = tx.q.FreeVolume(tx.ctx, sqlitedb.FreeVolumeParams{Server: set.Server, TargetGitHubID: set.TargetGitHubID})
	if errors.Is(err, sql.ErrNoRows) {
		name, err = tx.newVolume()
	}
	if err != nil {
		return "", err
	}
	return name, tx.q.TakeVolume(tx.ctx, sqlitedb.TakeVolumeParams{
		Name: name, Server: set.Server, TargetGitHubID: set.TargetGitHubID, URL: set.URL, RunnerID: runnerID, LastUsedAt: stamp(tx.now)})
}

// newVolume draws a name, since the engine gives a volume that it has to whoever
// asks for one by its name.
func (tx *Tx) newVolume() (name string, err error) {
	instance, err := tx.q.Instance(tx.ctx)
	return "runpool-cache-" + instance + "-" + strings.ToLower(rand.Text()[:16]), err
}

// RecordVolumeSize keeps how large a cache volume is.
func (tx *Tx) RecordVolumeSize(name string, sizeBytes int64) error {
	found, err := tx.q.SetVolumeSize(tx.ctx, sqlitedb.SetVolumeSizeParams{SizeBytes: sizeBytes, MeasuredAt: stamp(tx.now), Name: name})
	return volumeError(name, found, err)
}

// RetireVolume is of a cache volume that is to go. A runner that has it keeps it
// until it is removed, and nobody gets it after.
func (tx *Tx) RetireVolume(name string) error {
	found, err := tx.q.RetireVolume(tx.ctx, name)
	return volumeError(name, found, err)
}

// ForgetVolume ends the record of a cache volume that is retiring and free. It comes
// after the engine has removed it, or nobody would know there whose it is.
func (tx *Tx) ForgetVolume(name string) error {
	row, err := tx.q.Volume(tx.ctx, name)
	if errors.Is(err, sql.ErrNoRows) {
		return volumeError(name, 0, nil)
	}
	if err != nil {
		return err
	}
	if row.Retiring == 0 || row.RunnerID != 0 {
		return fmt.Errorf("%w: the cache volume %s still serves", ErrWrongState, name)
	}
	return tx.q.DeleteVolume(tx.ctx, name)
}

// volumeError is that of a statement about one cache volume, which found it or not.
func volumeError(name string, found int64, err error) error {
	if err == nil && found == 0 {
		return fmt.Errorf("%w: the cache volume %s", ErrNotFound, name)
	}
	return err
}

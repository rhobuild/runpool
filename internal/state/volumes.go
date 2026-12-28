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
	for i, of := range rows {
		row := of.CacheVolume
		volumes[i] = Volume{
			Name: row.Name, Target: targetOf(of.Target), RunnerID: row.RunnerID.Int64, LastUsedAt: moment(row.LastUsedAt),
			Retiring: row.Retiring != 0, SizeBytes: row.SizeBytes, MeasuredAt: moment(row.MeasuredAt),
		}
	}
	return volumes, nil
}

// TakeVolume gives a runner a cache volume of the repository of its scale set, for
// itself alone until it is removed: the free one that was used last, or a new one
// when none is free. It comes before the engine makes the volume, so that there is
// none there whose row was lost. A runner that has one already is given it again, and
// nothing changes.
func (tx *Tx) TakeVolume(runnerID int64) (name string, err error) {
	taker, err := tx.runnerIn(runnerID, RunnerCreating)
	if err != nil {
		return "", err
	}
	if name, err = tx.q.VolumeOfRunner(tx.ctx, key(runnerID)); !errors.Is(err, sql.ErrNoRows) {
		return name, err
	}
	set, err := tx.scaleSet(taker.ScaleSetID.Int64)
	if err != nil {
		return "", err
	}
	target, err := tx.q.Target(tx.ctx, set.TargetID)
	if err != nil {
		return "", err
	}
	if address.Scope(target.Scope) != address.Repository {
		return "", fmt.Errorf("a cache volume is of one repository, and the scale set %s serves an %s", set.Name, target.Scope)
	}
	name, err = tx.q.FreeVolume(tx.ctx, target.ID)
	if errors.Is(err, sql.ErrNoRows) {
		name, err = tx.newVolume()
	}
	if err != nil {
		return "", err
	}
	return name, tx.q.TakeVolume(tx.ctx, sqlitedb.TakeVolumeParams{
		Name: name, TargetID: target.ID, RunnerID: key(runnerID), LastUsedAt: stamp(tx.now)})
}

// newVolume draws a name, since the engine gives a volume that it has to whoever
// asks for one by its name.
func (tx *Tx) newVolume() (name string, err error) {
	instance, err := tx.q.Instance(tx.ctx)
	return "runpool-cache-" + instance + "-" + strings.ToLower(rand.Text()[:16]), err
}

// RecordVolumeSize keeps how large a cache volume is.
func (tx *Tx) RecordVolumeSize(name string, sizeBytes int64) error {
	if sizeBytes < 0 {
		return fmt.Errorf("the cache volume %s has %d bytes, which are never less than none", name, sizeBytes)
	}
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
	if row.Retiring == 0 || row.RunnerID.Valid {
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

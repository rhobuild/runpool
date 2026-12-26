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
	Name    string    // which no other volume ever has
	Place   Place     // always a repository
	Runner  int64     // the one that has it, or 0 while it is free
	Used    time.Time // when a runner last took it or gave it back
	Leaving bool      // it is given to nobody any more, and the engine may still have it

	Bytes    int64 // when it was last measured
	Measured time.Time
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
			Name: row.Name, Runner: row.Runner, Used: moment(row.UsedAt), Leaving: row.Leaving != 0,
			Place: Place{Server: row.Server, Scope: address.Repository, Number: row.Address, URL: row.URL},
			Bytes: row.Bytes, Measured: moment(row.MeasuredAt),
		}
	}
	return volumes, nil
}

// TakeVolume gives a runner a cache volume of the repository of its scale set, for
// itself alone until it is gone: the free one that was used last, or a new one
// when none is free. It comes before the engine makes the volume, so that there is
// none there whose row was lost.
func (tx *Tx) TakeVolume(runner int64) (name string, err error) {
	taker, err := tx.runnerIn(runner, RunnerCreating)
	if err != nil {
		return "", err
	}
	set, err := tx.set(taker.ScaleSet)
	if err != nil {
		return "", err
	}
	if address.Scope(set.Scope) != address.Repository {
		return "", fmt.Errorf("a cache volume is of one repository, and the scale set %s serves an %s", set.Name, set.Scope)
	}
	name, err = tx.q.FreeVolume(tx.ctx, sqlitedb.FreeVolumeParams{Server: set.Server, Address: set.Address})
	if errors.Is(err, sql.ErrNoRows) {
		name, err = tx.newVolume()
	}
	if err != nil {
		return "", err
	}
	return name, tx.q.TakeVolume(tx.ctx, sqlitedb.TakeVolumeParams{
		Name: name, Server: set.Server, Address: set.Address, URL: set.URL, Runner: runner, UsedAt: stamp(tx.now)})
}

// newVolume draws a name, since the engine gives a volume that it has to whoever
// asks for one by its name.
func (tx *Tx) newVolume() (name string, err error) {
	instance, err := tx.q.Instance(tx.ctx)
	return "runpool-cache-" + instance + "-" + strings.ToLower(rand.Text()[:16]), err
}

// VolumeMeasured keeps how large a cache volume is.
func (tx *Tx) VolumeMeasured(name string, bytes int64) error {
	found, err := tx.q.MeasureVolume(tx.ctx, sqlitedb.MeasureVolumeParams{Bytes: bytes, MeasuredAt: stamp(tx.now), Name: name})
	return volumeError(name, found, err)
}

// RetireVolume is of a cache volume that is to go. A runner that has it keeps it
// until it is gone, and nobody gets it after.
func (tx *Tx) RetireVolume(name string) error {
	found, err := tx.q.RetireVolume(tx.ctx, name)
	return volumeError(name, found, err)
}

// ForgetVolume ends the record of a cache volume that leaves and is free. It comes
// after the engine has removed it, or nobody would know there whose it is.
func (tx *Tx) ForgetVolume(name string) error {
	row, err := tx.q.Volume(tx.ctx, name)
	if errors.Is(err, sql.ErrNoRows) {
		return volumeError(name, 0, nil)
	}
	if err != nil {
		return err
	}
	if row.Leaving == 0 || row.Runner != 0 {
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

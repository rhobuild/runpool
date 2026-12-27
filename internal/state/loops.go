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

// Loop is the last heartbeat of one loop of the controller.
type Loop struct {
	Name            LoopName
	LastHeartbeatAt time.Time // when its last pass ended, or zero when none ever did
	Error           string    // what failed in that pass, or nothing when it was good
	ErrorSince      time.Time // when the first of those that failed in a row ended
}

// LoopName is a loop of the controller by its work.
type LoopName string

const (
	LoopSessions LoopName = "sessions"
	LoopCount    LoopName = "count"
	LoopDisk     LoopName = "disk"
	LoopNetwork  LoopName = "network"
	LoopRunner   LoopName = "runner"
)

var loops = [...]LoopName{LoopSessions, LoopCount, LoopDisk, LoopNetwork, LoopRunner}

// Loops gives every loop that this program has, also one with no heartbeat yet. One
// that only another version has is not there, or it would look as if it had stopped.
func (v *View) Loops() ([]Loop, error) {
	rows, err := v.q.Loops(v.ctx)
	if err != nil {
		return nil, err
	}
	all := make([]Loop, len(loops))
	for i, name := range loops {
		all[i].Name = name
		for _, row := range rows {
			if row.Name == string(name) {
				all[i] = Loop{Name: name, LastHeartbeatAt: moment(row.LastHeartbeatAt), Error: row.Error, ErrorSince: moment(row.ErrorSince)}
			}
		}
	}
	return all, nil
}

// RecordHeartbeat keeps that a pass of a loop ended now, and what failed in it, or
// nothing. A pass that failed is a heartbeat too. The moment of the first failure
// stays until a pass is good, also when another thing fails.
func (tx *Tx) RecordHeartbeat(loop LoopName, failed string) error {
	if !slices.Contains(loops[:], loop) {
		return fmt.Errorf("the controller has no loop %q, so nobody would look for its heartbeat", loop)
	}
	row, err := tx.q.Loop(tx.ctx, string(loop))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var since int64
	if failed != "" {
		since = tx.since(row.ErrorSince)
	}
	return tx.q.SaveLoop(tx.ctx, sqlitedb.SaveLoopParams{
		Name: string(loop), LastHeartbeatAt: stamp(tx.now), Error: cut(failed), ErrorSince: since})
}

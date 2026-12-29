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

// Silence is how old the last heartbeat of a loop is once the loop has stopped. Two of a listener
// may be three minutes and three quarters apart.
const Silence = 4 * time.Minute

// Loop is the last heartbeat of one loop of the controller.
type Loop struct {
	Name            LoopName
	LastHeartbeatAt time.Time // when its last pass ended, or zero when none ever did
	Error           string    // what failed in that pass and no other row says, or nothing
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

// RecordHeartbeat keeps that a pass of a loop ended now, and what failed in it that no
// other row says, or nothing. A pass that failed is a heartbeat too. The moment of the first
// failure stays until a pass is good, also when another thing fails.
func (tx *Tx) RecordHeartbeat(loop LoopName, failed string) error {
	return tx.RecordLoop(Loop{Name: loop, LastHeartbeatAt: tx.now, Error: failed, ErrorSince: tx.now})
}

// RecordLoop is RecordHeartbeat with moments that are given, for a heartbeat that is
// written beside its loop. With those of the writing, a store that took nothing for some
// time would show a loop that stands still as one that has just passed. The first failure
// may be one of the last controller, which nobody here knows of, so the older one stays.
func (tx *Tx) RecordLoop(last Loop) error {
	if !slices.Contains(loops[:], last.Name) {
		return fmt.Errorf("the controller has no loop %q, so nobody would look for its heartbeat", last.Name)
	}
	row, err := tx.q.Loop(tx.ctx, string(last.Name))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var since int64
	if last.Error != "" {
		since = stamp(last.ErrorSince)
		if row.ErrorSince != 0 {
			since = min(since, row.ErrorSince)
		}
	}
	if err := tx.hear(); err != nil {
		return err
	}
	return tx.q.SaveLoop(tx.ctx, sqlitedb.SaveLoopParams{
		Name: string(last.Name), LastHeartbeatAt: stamp(last.LastHeartbeatAt), Error: cut(last.Error), ErrorSince: since})
}

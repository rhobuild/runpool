// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"time"

	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// forgottenAtOnce holds a change to a small part of a long history. One that was
// cut at its limit would begin again each time, and none of it would ever end.
const forgottenAtOnce = 1000

// History gives the last runners that are over and had a job, the newest first and no more than
// most, and how many of those the state still has. No runner is both here and in Runners.
func (v *View) History(most int) (last []Runner, total int, err error) {
	if last, err = runnersOf(v.q.LastJobs(v.ctx, int64(most))); err != nil {
		return nil, 0, err
	}
	all, err := v.q.CountJobs(v.ctx)
	return last, int(all), err
}

// ForgetHistory ends the record of the runners that are over and were removed an
// age ago, or of a part of them, the oldest first. When there may be more it says
// so, and the next part is for a change of its own. One whose job GitHub may still
// count, or that GitHub may still have, stays whatever its age. The age is by the
// clock that the machine had as each was removed, and by the one that it has now, so
// after a clock is corrected they go sooner or later by as much.
//
// After the runners go the scale sets that are retired and have none left, and after
// those the targets that nothing is of.
func (tx *Tx) ForgetHistory(age time.Duration) (more bool, err error) {
	forgotten, err := tx.q.DeleteOldRunners(tx.ctx, sqlitedb.DeleteOldRunnersParams{
		RemovedUntil: stamp(tx.now.Add(-age)), Most: forgottenAtOnce})
	if err != nil {
		return false, err
	}
	if err := tx.q.DeleteOldScaleSets(tx.ctx); err != nil {
		return false, err
	}
	return forgotten == forgottenAtOnce, tx.q.DeleteUnusedTargets(tx.ctx)
}

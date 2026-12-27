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

// ForgetHistory ends the record of the runners that are over and were removed an
// age ago, or of a part of them. When there may be more it says so, and the next
// part is for a change of its own. One whose job GitHub may still count, or that
// GitHub may still have, stays whatever its age.
func (tx *Tx) ForgetHistory(age time.Duration) (more bool, err error) {
	forgotten, err := tx.q.DeleteOldRunners(tx.ctx, sqlitedb.DeleteOldRunnersParams{
		RemovedUntil: stamp(tx.now.Add(-age)), Most: forgottenAtOnce})
	return forgotten == forgottenAtOnce, err
}

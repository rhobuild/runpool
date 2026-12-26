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

// Forget ends the record of the runners that are over and have been gone for an
// age, and says whether there may be more of them. One whose job may still be in
// a number of its set, or that GitHub may still have, stays whatever its age.
func (tx *Tx) Forget(age time.Duration) (more bool, err error) {
	forgotten, err := tx.q.Forget(tx.ctx, sqlitedb.ForgetParams{GoneBy: stamp(tx.now.Add(-age)), Most: forgottenAtOnce})
	return forgotten == forgottenAtOnce, err
}

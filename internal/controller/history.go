// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state"
)

// forgets is how long after the history was cut to its age that is done again.
const forgets = time.Hour

// history ends the record of each runner that is older than the configuration keeps, until ctx ends.
// A long one ends in many changes, and whoever else writes comes in between.
func (c *controller) history(ctx context.Context) {
	for refused := new(trouble); ; {
		more, next := false, forgets
		err := c.store.Update(ctx, func(tx *state.Tx) (err error) {
			more, err = tx.ForgetHistory(c.File.History.MaxAge)
			return err
		})
		if ctx.Err() != nil {
			return
		}
		refused.tell(c.Log, "the end of the old history", err)
		switch {
		case err != nil:
			next = again
		case more:
			next = 0
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(next):
		}
	}
}

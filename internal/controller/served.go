// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"

	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// Served gives each set that is not retired as the last controller left it, for the pool of this
// one: how many jobs it has, since the next opening may say none, and how its last starts went, or
// a restart would end the pause of one that fails. The rest of a set is of the configuration.
func (b Book) Served(ctx context.Context) (sets []runners.Served, err error) {
	err = b.Store.View(ctx, func(v *state.View) error {
		all, err := v.ScaleSets()
		for _, s := range all {
			if s.State != state.ScaleSetRetired {
				sets = append(sets, runners.Served{
					ScaleSetID: s.ID, Profile: s.Profile,
					Said: runners.Number{AssignedJobs: s.AssignedJobs, CountedAt: s.AssignedJobsCountedAt},
					Last: runners.Standing{Failures: s.ConsecutiveStartFailures, StartRetryAt: s.StartRetryAt},
				})
			}
		}
		return err
	})
	return sets, err
}

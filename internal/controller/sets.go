// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"

	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// SetBook is the store, for internal/scalesets. Each call is a change of its own.
type SetBook struct{ Store *state.Store }

var _ scalesets.Book = SetBook{}

func (b SetBook) ScaleSets(ctx context.Context) (rows []scalesets.Row, err error) {
	err = b.Store.View(ctx, func(v *state.View) error {
		all, err := v.ScaleSets()
		for _, s := range all {
			if s.State != state.ScaleSetRetired {
				rows = append(rows, scaleSetRow(s))
			}
		}
		return err
	})
	return rows, err
}

func (b SetBook) EnsureScaleSet(ctx context.Context, w scalesets.Wanted) (row scalesets.Row, err error) {
	err = b.Store.Update(ctx, func(tx *state.Tx) error {
		s, err := tx.EnsureScaleSet(state.NewScaleSet{
			Target:      state.Target(w.Target),
			RunnerGroup: state.RunnerGroup{GitHubID: w.RunnerGroup.GitHubID, Name: w.RunnerGroup.Name, Public: w.RunnerGroup.Public},
			Profile:     w.Profile, Architecture: w.Architecture, Labels: w.Labels,
		})
		row = scaleSetRow(s)
		return err
	})
	return row, err
}

func (b SetBook) MarkScaleSetServing(ctx context.Context, id int64, githubID int) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.MarkScaleSetServing(id, githubID) })
}

func (b SetBook) FailScaleSet(ctx context.Context, id int64, code, message string) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.FailScaleSet(id, code, message) })
}

func (b SetBook) FailScaleSetMadeOtherwise(ctx context.Context, id int64, githubID int, code, message string) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.FailScaleSetMadeOtherwise(id, githubID, code, message) })
}

func (b SetBook) SetScaleSetError(ctx context.Context, id int64, code, message string) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.SetScaleSetError(id, code, message) })
}

func (b SetBook) ClearScaleSetError(ctx context.Context, id int64) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.ClearScaleSetError(id) })
}

func (b SetBook) Kept(message string) string { return state.Kept(message) }

func (b SetBook) RetireScaleSet(ctx context.Context, id int64) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.RetireScaleSet(id) })
}

func (b SetBook) MarkScaleSetRetired(ctx context.Context, id int64) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.MarkScaleSetRetired(id) })
}

func (b SetBook) RecordUnservedTargets(ctx context.Context, targets []scalesets.UnservedTarget) error {
	all := make([]state.UnservedTarget, len(targets))
	for i, t := range targets {
		all[i] = state.UnservedTarget{URL: t.URL, RunnerGroup: t.RunnerGroup, ErrorInfo: state.ErrorInfo(t.ErrorInfo)}
	}
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.RecordUnservedTargets(all) })
}

func (b SetBook) Runners(ctx context.Context) (left []scalesets.Runner, err error) {
	err = b.Store.View(ctx, func(v *state.View) error {
		all, err := v.Runners()
		for _, r := range all {
			// The store gives those too whose job GitHub may still count, and no set waits for them.
			if r.RemovedAt.IsZero() || r.AbsentAtGitHubSince.IsZero() {
				left = append(left, scalesets.Runner{ID: r.ID, ScaleSetID: r.ScaleSetID, RemovedAt: r.RemovedAt, AbsentAtGitHubSince: r.AbsentAtGitHubSince})
			}
		}
		return err
	})
	return left, err
}

func (b SetBook) RecordRunnerAbsent(ctx context.Context, runnerID int64) error {
	return b.Store.Update(ctx, func(tx *state.Tx) error { return tx.RecordRunnerAbsent(runnerID) })
}

// scaleSetRow gives a set as the store has it. By which credential GitHub is asked about it, whether its
// jobs get a cache volume, and whether it may have those of public repositories, are of the configuration alone.
func scaleSetRow(s state.ScaleSet) scalesets.Row {
	names := make([]string, len(s.Labels))
	for i, l := range s.Labels {
		names[i] = l.Name
	}
	return scalesets.Row{
		ID: s.ID, Name: s.Name, GitHubID: s.GitHubID, State: scalesets.State(s.State), ErrorInfo: scalesets.ErrorInfo(s.ErrorInfo),
		Wanted: scalesets.Wanted{
			Target:      scalesets.Target(s.Target),
			RunnerGroup: scalesets.RunnerGroup{GitHubID: s.RunnerGroup.GitHubID, Name: s.RunnerGroup.Name, Public: s.RunnerGroup.Public},
			Profile:     s.Profile, Architecture: s.Architecture, Labels: names,
		},
	}
}

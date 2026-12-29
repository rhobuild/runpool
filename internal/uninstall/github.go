// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package uninstall

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
)

const (
	// counts is how long GitHub is asked again when that may bring another answer: about a job that it still
	// counts after its runner ended, and when it asks to wait. Again is the time between two rounds.
	counts, again = 5 * time.Minute, 10 * time.Second
)

// question is one for GitHub about a scale set.
type question struct {
	of    scalesets.Row
	ask   func(by runners.GitHub) error
	ended bool                  // its runner has, or may be ended, so a job that GitHub counts is over
	told  func(err error) error // hears what came of it once, and what it gives ends the command
}

// asks has GitHub answer each question, and leaves a credential alone for as long as GitHub asks for that.
func (r *removal) asks(ctx context.Context, all []question) error {
	for over := time.Now().Add(counts); len(all) > 0; {
		var later []question
		for _, one := range all {
			var err error
			github, hold := r.GitHub(one.of)
			if time.Until(hold.Until()) <= 0 {
				err = one.ask(github)
				hold.Heard(err)
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			waits := one.ended && errors.Is(err, runners.ErrWorks) && time.Now().Before(over)
			if until := hold.Until(); time.Until(until) > 0 {
				waits = until.Before(over)
				err = fmt.Errorf("GitHub asks this credential to wait until %s", until.UTC().Format("15:04:05 UTC"))
			}
			if waits {
				later = append(later, one)
			} else if err := one.told(err); err != nil {
				return err
			}
		}
		if all = later; len(all) == 0 {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(again):
		}
	}
	return ctx.Err()
}

// free takes the runners out of GitHub, which gives them no job after that. One that it does not let go may
// have a job. While its capsule runs that ends the command, unless its job may end.
func (r *removal) free(ctx context.Context) error {
	of := map[int64]scalesets.Row{}
	for _, set := range r.sets {
		of[set.ID] = set.Row
	}
	var all []question
	for _, one := range r.Runners {
		set, found := of[one.ScaleSetID]
		// GitHub is told of a runner once its capsule is there.
		if !found || one.State == state.RunnerCreating || !one.AbsentAtGitHubSince.IsZero() {
			continue
		}
		asked := runners.Runner{ID: one.ID, Name: one.Name, ScaleSetID: one.ScaleSetID, GitHubID: one.GitHubID}
		ended := r.StopJobs || !slices.ContainsFunc(r.Objects, func(o engine.Object) bool { return runs(o) && o.Owner.Runner == one.Name })
		all = append(all, question{
			of: set, ended: ended,
			ask: func(by runners.GitHub) error { return runners.Deregister(ctx, by, &asked) },
			told: func(err error) error {
				switch {
				case err == nil:
					r.absent[one.ID] = true
				case !ended:
					return r.lets([]Job{{Runner: one.Name, Unsure: err}})
				default:
					r.stay(fmt.Errorf("take the runner %s out of GitHub: %w", one.Name, err))
				}
				return nil
			},
		})
	}
	return r.asks(ctx, all)
}

// retire has GitHub delete each set that was found, once all of its runners are over. One that has to wait
// for a runner is not named, since that runner is, or what the machine still has of it.
func (r *removal) retire(ctx context.Context) error {
	if len(r.sets) == 0 {
		return nil
	}
	waits := map[int64]bool{}
	if err := r.Store.View(ctx, func(v *state.View) error {
		all, err := v.Runners()
		for _, one := range all {
			waits[one.ScaleSetID] = waits[one.ScaleSetID] || one.RemovedAt.IsZero() || one.AbsentAtGitHubSince.IsZero()
		}
		return err
	}); err != nil {
		return fmt.Errorf("read which runners are over: %w", err)
	}
	var all []question
	for _, set := range r.sets {
		if waits[set.ID] {
			continue
		}
		all = append(all, question{
			of:  set.Row,
			ask: func(runners.GitHub) error { return r.Delete(ctx, set) },
			told: func(err error) error {
				if err != nil {
					r.stay(fmt.Errorf("delete the scale set %s of %s: %w", set.Name, set.Target.URL, err))
					return nil
				}
				return r.write(ctx, "that GitHub has no scale set "+set.Name, func(tx *state.Tx) error {
					if set.State != scalesets.Retiring { // The controller had not begun with it.
						if err := tx.RetireScaleSet(set.ID); err != nil {
							return err
						}
					}
					return tx.MarkScaleSetRetired(set.ID)
				})
			},
		})
	}
	return r.asks(ctx, all)
}

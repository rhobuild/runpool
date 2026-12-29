// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package uninstall takes away what one instance of Runpool made. It shows all of it first, and
// nothing goes before that.
package uninstall

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// Inventory is what one instance has.
type Inventory struct {
	Instance string
	Runners  []state.Runner  // that the machine or GitHub may still have
	Sets     []scalesets.Row // that are not retired
	Volumes  []state.Volume
	Images   []state.Image
	PulledBy state.Engine    // whose the images are, or none when the state does not say it
	Objects  []engine.Object // each that has the labels of the instance, whatever the state says of it
	Unread   []error         // each may hide more of all this, and one has all that is wrong with the state
}

// Look reads what the instance of a store has, there and in the engine, and changes neither. A
// controller may work meanwhile, so no two parts are of one moment. What cannot be read hides nothing
// else. Its error is of a state that does not say whose it is.
func Look(ctx context.Context, store *state.Store, sets func(ctx context.Context) ([]scalesets.Row, error),
	owned func(ctx context.Context, of engine.Owner) ([]engine.Object, error)) (i Inventory, err error) {
	i.Instance = store.Instance()
	if !engine.OneInstance(i.Instance) { // The engine may take it for the word for every instance.
		return i, fmt.Errorf("%w (its instance is %q, which names none)", state.ErrDamaged, i.Instance)
	}
	// It may give fewer rows than it had, and no error. When it is damaged, what cannot be read of it is
	// of that damage, in whatever words it comes.
	ofState := []error{store.Intact(ctx)}
	asked := func(what string, err error) {
		if err != nil {
			ofState = append(ofState, fmt.Errorf("%s: %w", what, err))
		}
	}
	asked("its runners", store.View(ctx, func(v *state.View) (err error) { i.Runners, err = v.Runners(); return err }))
	asked("its cache volumes", store.View(ctx, func(v *state.View) (err error) { i.Volumes, err = v.Volumes(); return err }))
	asked("its images", store.View(ctx, func(v *state.View) (err error) { i.Images, err = v.Images(); return err }))
	asked("its container engine", store.View(ctx, func(v *state.View) error {
		host, err := v.Host()
		i.PulledBy = host.Engine
		return err
	}))
	i.Sets, err = sets(ctx)
	asked("its scale sets", err)
	// The state gives those too whose job GitHub may still count, and nobody has them any more.
	i.Runners = slices.DeleteFunc(i.Runners, func(r state.Runner) bool { return !r.RemovedAt.IsZero() && !r.AbsentAtGitHubSince.IsZero() })
	if err := errors.Join(ofState...); err != nil {
		i.Unread = append(i.Unread, err)
	}
	if i.Objects, err = owned(ctx, engine.Owner{Instance: i.Instance}); err != nil {
		i.Unread = append(i.Unread, fmt.Errorf("what the container engine has of it: %w", err))
	}
	return i, nil
}

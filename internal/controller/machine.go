// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// Machine has the capsules of one instance, for internal/runners.
type Machine struct {
	Maker    capsule.Maker
	Instance string
	// Job gives what the capsule of a runner is made for, but for whose it is.
	Job func(ctx context.Context, r runners.Runner) (capsule.Job, error)
}

func (m Machine) Run(ctx context.Context, r runners.Runner, ask func(ctx context.Context) (secret.Text, error), tell runners.Tell) (runners.Exit, error) {
	job, err := m.Job(ctx, r)
	if err != nil {
		return runners.Exit{}, err
	}
	job.Instance, job.Runner = m.Instance, r.Name
	return ended(m.Maker.Run(ctx, job, func(ctx context.Context, _ string) (secret.Text, error) { return ask(ctx) }, capsule.Tell(tell)))
}

func (m Machine) Stay(ctx context.Context, name string, tell runners.Tell) (runners.Exit, error) {
	return ended(m.Maker.Stay(ctx, m.Instance, name, capsule.Tell(tell)))
}

func (m Machine) Stop(ctx context.Context, name string) error {
	return m.Maker.Stop(ctx, m.Instance, name)
}

func (m Machine) Remove(ctx context.Context, name string) error {
	return m.Maker.Remove(ctx, m.Instance, name)
}

func (m Machine) Owned(ctx context.Context) ([]string, error) {
	all, err := m.Maker.Engine.Owned(ctx, engine.Owner{Instance: m.Instance})
	names := map[string]bool{}
	for _, one := range all {
		names[one.Owner.Runner] = true
	}
	delete(names, "") // What is of no runner is of the instance itself, as its uplink is.
	if errors.Is(err, engine.ErrUnavailable) {
		err = fmt.Errorf("%w: %w", runners.ErrNoAnswer, err)
	}
	return slices.Sorted(maps.Keys(names)), err
}

func ended(state engine.State, err error) (runners.Exit, error) {
	if errors.Is(err, engine.ErrNotFound) {
		err = fmt.Errorf("%w: %w", runners.ErrNotThere, err)
	}
	return runners.Exit{Code: state.Code, At: state.Ended}, err
}

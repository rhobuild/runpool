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
	// Job gives what the capsule of a runner is made for, but for whose it is. Its image is the one
	// that the runner has, whatever is in force by now.
	Job func(ctx context.Context, r runners.Runner) (capsule.Job, error)
}

func (m Machine) Run(ctx context.Context, r runners.Runner, ask func(ctx context.Context) (secret.Text, error), tell runners.Tell) (runners.Exit, error) {
	return m.run(ctx, r, func(*capsule.Job) {}, func(ctx context.Context, _ string) (secret.Text, error) { return ask(ctx) }, tell)
}

// Try makes the capsule of a runner as Run does, has it do what a job does with Docker, and gives the
// version of the runner in its image once it waits for a credential, which it never gets. A plain one
// has no variable and no file of the profile. The error has capsule.ErrUnready in it when the capsule said
// itself why no job works there, and runners.ErrUnfit when that is that the image has not what a job
// needs. Both stay true of a trial that was cut after that. It is what a runners.Trial of an image runs.
func (m Machine) Try(ctx context.Context, r runners.Runner, plain bool, trouble func(error)) (runnerVersion string, err error) {
	ready := errors.New("it is only tried")
	try := func(job *capsule.Job) {
		if job.Try = true; plain {
			job.Variables, job.Files = nil, nil
		}
	}
	_, err = m.run(ctx, r, try, func(_ context.Context, version string) (secret.Text, error) {
		runnerVersion = version
		return secret.Text{}, ready
	}, runners.Tell{Busy: func() {}, Trouble: trouble})
	if errors.Is(err, ready) {
		return runnerVersion, nil
	}
	return "", err
}

func (m Machine) run(ctx context.Context, r runners.Runner, as func(*capsule.Job), ask capsule.Credential, tell runners.Tell) (runners.Exit, error) {
	job, err := m.Job(ctx, r)
	if err != nil {
		return runners.Exit{}, err
	}
	job.Instance, job.Runner = m.Instance, r.Name
	as(&job)
	return ended(m.Maker.Run(ctx, job, ask, capsule.Tell(tell)))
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
	switch {
	case errors.Is(err, engine.ErrNotFound):
		err = fmt.Errorf("%w: %w", runners.ErrNotThere, err)
	case errors.Is(err, capsule.ErrLacks):
		err = fmt.Errorf("%w: %w", runners.ErrUnfit, err)
	}
	return runners.Exit{Code: state.Code, At: state.Ended}, err
}

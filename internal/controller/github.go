// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// workFolder is where a runner puts what its jobs check out, in the folder of the runner.
const workFolder = "_work"

// GitHub is one scale set there, for internal/runners.
type GitHub struct {
	Client *githubactions.Client
	Set    int // GitHub's number of it
}

func (g GitHub) NewRunner(ctx context.Context, name string) (int64, secret.Text, error) {
	given, err := g.Client.NewRunner(ctx, g.Set, name, workFolder)
	return int64(given.RunnerID), given.Encoded, limited(err)
}

func (g GitHub) RunnerNamed(ctx context.Context, name string) (int64, bool, error) {
	number, found, err := g.Client.RunnerNamed(ctx, name)
	return int64(number), found, limited(err)
}

func (g GitHub) RemoveRunner(ctx context.Context, number int64) (left bool, err error) {
	err = g.Client.RemoveRunner(ctx, int(number))
	switch {
	case err == nil, errors.Is(err, githubactions.ErrRunnerNotFound):
		return true, nil
	case errors.Is(err, githubactions.ErrJobStillRunning):
		return false, nil
	}
	return false, limited(err)
}

// limited marks the error by which GitHub asks to wait.
func limited(err error) error {
	if e, ok := errors.AsType[*githubactions.Error](err); ok && errors.Is(e, githubactions.ErrLimited) {
		return &runners.Limited{For: e.RetryAfter, Err: err}
	}
	return err
}

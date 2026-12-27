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
	Client           *githubactions.Client
	ScaleSetGitHubID int
}

func (g GitHub) NewRunner(ctx context.Context, name string) (int64, secret.Text, error) {
	given, err := g.Client.NewRunner(ctx, g.ScaleSetGitHubID, name, workFolder)
	return int64(given.RunnerID), given.Encoded, limited(err)
}

func (g GitHub) RunnerNamed(ctx context.Context, name string) (int64, bool, error) {
	githubID, found, err := g.Client.RunnerNamed(ctx, name)
	return int64(githubID), found, limited(err)
}

func (g GitHub) RemoveRunner(ctx context.Context, githubID int64) (absent bool, err error) {
	err = g.Client.RemoveRunner(ctx, int(githubID))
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

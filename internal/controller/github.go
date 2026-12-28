// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"

	"github.com/rhobuild/runpool/v2/internal/controller/account"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// workFolder is where a runner puts what its jobs check out, in the folder of the runner.
const workFolder = "_work"

// GitHub is one scale set there, for internal/runners. Its runners are led by the same one for as
// long as the program runs, so it looks up at each call by what GitHub is asked.
type GitHub struct {
	Accounts *account.Accounts
	// Row gives the scale set as it is now, to several runners at once. It has no credential while
	// nobody knows by which one GitHub is asked about it.
	Row func() scalesets.Row
}

func (g GitHub) NewRunner(ctx context.Context, name string) (githubID int64, credential secret.Text, err error) {
	err = g.ask(ctx, func(c *githubactions.Client, scaleSetGitHubID int) error {
		given, err := c.NewRunner(ctx, scaleSetGitHubID, name, workFolder)
		githubID, credential = int64(given.RunnerID), given.Encoded
		return err
	})
	return githubID, credential, err
}

func (g GitHub) RunnerNamed(ctx context.Context, name string) (githubID int64, found bool, err error) {
	err = g.ask(ctx, func(c *githubactions.Client, _ int) error {
		id, is, err := c.RunnerNamed(ctx, name)
		githubID, found = int64(id), is
		return err
	})
	return githubID, found, err
}

func (g GitHub) RemoveRunner(ctx context.Context, githubID int64) (absent bool, err error) {
	err = g.ask(ctx, func(c *githubactions.Client, _ int) error { return c.RemoveRunner(ctx, int(githubID)) })
	switch {
	case err == nil, errors.Is(err, githubactions.ErrRunnerNotFound):
		return true, nil
	case errors.Is(err, githubactions.ErrJobStillRunning):
		return false, nil
	}
	return false, err
}

func (g GitHub) ask(ctx context.Context, do func(c *githubactions.Client, scaleSetGitHubID int) error) error {
	row := g.Row()
	if row.Credential == "" {
		return fmt.Errorf("nobody knows yet by which credential GitHub is asked about the scale set %s", row.Name)
	}
	by := asker{g.Accounts, row.Credential, row.Target.URL}
	return by.ask(ctx, func(c *githubactions.Client) error { return do(c, row.GitHubID) })
}

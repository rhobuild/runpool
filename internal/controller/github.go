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

// GitHub is one scale set there, for internal/runners. Whoever leads a runner looks it up before each
// question, with the pause of the credential that is in the row. Who asks by that credential is looked
// up inside each call, since a refusal may bring another secret.
type GitHub struct {
	Accounts *account.Accounts
	Row      scalesets.Row // which has no credential while nobody knows one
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
	if g.Row.Credential == "" {
		return fmt.Errorf("nobody knows yet by which credential GitHub is asked about the scale set %s", g.Row.Name)
	}
	by := asker{g.Accounts, g.Row.Credential, g.Row.Target.URL}
	return by.ask(ctx, func(c *githubactions.Client) error { return do(c, g.Row.GitHubID) })
}

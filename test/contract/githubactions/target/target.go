// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package target is what the weekly contract with GitHub runs against. It reads it from the
// environment, where a workflow puts what GitHub's settings hold, and makes the tokens.
package target

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/evidence"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/live"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// The names by which the environment gives it, beside the two of the App.
const (
	repositoryA = "RUNPOOL_CONTRACT_REPO_A"
	repositoryB = "RUNPOOL_CONTRACT_REPO_B"
	kept        = "RUNPOOL_CONTRACT_ARTIFACT_DIR"
)

// Target is two repositories of the organization where the App is installed.
type Target struct {
	RepositoryA, RepositoryB rest.Repository
	// Organization and Repository, which is the A, are the places that have scale sets.
	Organization, Repository Scope
	Evidence                 evidence.Folder // for what the contracts see
}

// ErrNone is an environment that gives nothing of a target: that of a call that asks
// nothing of GitHub.
var ErrNone = errors.New("this asks the real GitHub")

// Run gives the target of the environment to the contracts, or an error when it is not whole.
// The tokens last for an hour, which is longer than the contracts, and end after them: until
// then anybody who had one could act with it. One that did not end is an error. The calls to
// GitHub go through h.
func Run(ctx context.Context, h *http.Client, contracts func(*Target, error)) error {
	var t Target
	contracts(&t, t.open(ctx, h))
	return t.revoke(ctx)
}

func (t *Target) open(ctx context.Context, h *http.Client) error {
	by, err := t.read()
	if err != nil {
		return err
	}
	// No program that a contract starts has a use for it.
	if err := os.Unsetenv(live.KeyName); err != nil {
		return err
	}
	app, err := by.REST(h)
	if err != nil {
		return err
	}
	if err := t.authorize(ctx, app, h); err != nil {
		return err
	}
	t.Evidence.Secrets = []secret.Text{t.Organization.Token, t.Repository.Token}
	return nil
}

// whole is a repository with its owner.
var whole = regexp.MustCompile(`^[^/\s]+/[^/\s]+$`)

// read takes the values of the environment, and gives the App. Its error names every one that
// lacks and not the first alone, since each try costs a run.
func (t *Target) read() (live.App, error) {
	names := []string{live.AppName, live.KeyName, repositoryA, repositoryB, kept}
	var lacks []string
	for _, name := range names {
		if os.Getenv(name) == "" {
			lacks = append(lacks, name)
		}
	}
	if len(lacks) == len(names) {
		return live.App{}, fmt.Errorf("%w: set %s", ErrNone, strings.Join(names, ", "))
	}
	if len(lacks) > 0 {
		return live.App{}, fmt.Errorf("the contract lacks a value for %s", strings.Join(lacks, ", "))
	}
	a, b := os.Getenv(repositoryA), os.Getenv(repositoryB)
	if !whole.MatchString(a) || !whole.MatchString(b) || a == b {
		return live.App{}, fmt.Errorf("%s and %s have to be two repositories, each as owner/name", repositoryA, repositoryB)
	}
	t.RepositoryA, t.RepositoryB, t.Evidence.Path = rest.Repository(a), rest.Repository(b), os.Getenv(kept)
	return live.App{ID: os.Getenv(live.AppName), Key: secret.Hide(os.Getenv(live.KeyName))}, nil
}

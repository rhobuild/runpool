// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package target is what the weekly contract with GitHub runs against. It finds the place
// through the App of the environment, makes the tokens, and has the contracts say and keep
// nothing that tells anybody which place it is.
package target

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/door"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/evidence"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place/live"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// kept is the name by which the environment gives the folder of the evidence, beside the two
// of the App.
const kept = "RUNPOOL_CONTRACT_ARTIFACT_DIR"

// Target is two repositories of the organization where the App is installed. The contracts use
// their names as they are, and write them freely: what they say goes through the door, and
// what they keep through Evidence.
type Target struct {
	RepositoryA, RepositoryB rest.Repository
	// Organization and Repository, which is the A, are the places that have scale sets.
	Organization, Repository Scope
	Evidence                 evidence.Folder // for what the contracts see

	names  live.Names
	reader *rest.App // whose token found them
}

// ErrNone is an environment that gives nothing of a target: that of a call that asks
// nothing of GitHub.
var ErrNone = errors.New("this asks the real GitHub")

// Run gives the target to the contracts, or an error when it is not whole, and gives the code
// with which they ended. With a whole one they run behind the door, in a program of their own.
// The tokens last for an hour, which is longer than the contracts, and end after them: until
// then anybody who had one could act with it. One that did not end is an error. The calls to
// GitHub go through h.
func Run(ctx context.Context, h *http.Client, contracts func(*Target, error) int) (int, error) {
	var t Target
	var code int
	app, folder, err := t.find(ctx, h)
	switch {
	case err != nil: // none of the contracts asks GitHub then, and the error has no name
		code, err = contracts(&t, err), nil
	case door.Behind():
		code = contracts(&t, t.open(ctx, app, folder, h))
	default:
		code, err = door.Open(ctx, os.Stdout, t.names.Public)
	}
	return code, errors.Join(err, t.revoke(ctx))
}

// find takes the App of the environment, and asks it for the place with a token that may do no
// more than that.
func (t *Target) find(ctx context.Context, h *http.Client) (app *rest.App, folder string, err error) {
	by, folder, err := read()
	if err != nil {
		return nil, "", err
	}
	if app, err = by.REST(h); err != nil {
		return nil, "", err
	}
	t.reader = app.Reader()
	t.names, err = live.Find(ctx, by.ID, t.reader)
	return app, folder, err
}

// open makes of the place what the contracts ask for.
func (t *Target) open(ctx context.Context, app *rest.App, folder string, h *http.Client) error {
	// No program that a contract starts has a use for the key, and a file that one wrote in the
	// folder by itself would be read with all that it says.
	if err := errors.Join(os.Unsetenv(live.KeyName), os.Unsetenv(kept)); err != nil {
		return err
	}
	t.RepositoryA, t.RepositoryB = t.names.Repository(place.RepositoryA), t.names.Repository(place.RepositoryB)
	if err := t.authorize(ctx, app, h); err != nil {
		return err
	}
	t.Evidence = evidence.In(folder, t.names.Public, t.Organization.Token, t.Repository.Token)
	return nil
}

// read takes the values of the environment. Its error names every one that lacks and not the
// first alone, since each try costs a run.
func read() (by live.App, folder string, err error) {
	names := []string{live.AppName, live.KeyName, kept}
	var lacks []string
	for _, name := range names {
		if os.Getenv(name) == "" {
			lacks = append(lacks, name)
		}
	}
	if len(lacks) == len(names) {
		return live.App{}, "", fmt.Errorf("%w: set %s", ErrNone, strings.Join(names, ", "))
	}
	if len(lacks) > 0 {
		return live.App{}, "", fmt.Errorf("the contract lacks a value for %s", strings.Join(lacks, ", "))
	}
	return live.App{ID: os.Getenv(live.AppName), Key: secret.Hide(os.Getenv(live.KeyName))}, os.Getenv(kept), nil
}

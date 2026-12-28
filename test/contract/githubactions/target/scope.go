// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package target

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// Scope is a place that has scale sets: its address, and the token that asks there.
type Scope struct {
	URL   string
	Token secret.Text
	http  *http.Client
}

// API is the client of GitHub's REST API with the token of the place, and with nothing
// that the computer has for something else.
func (s Scope) API() *rest.Client {
	return rest.New(func(context.Context) (secret.Text, error) { return s.Token, nil }, s.http)
}

// authorize gives each place a token of its own, which may do what a contract asks there and
// no more, so a contract that holds says also that those permissions are enough.
func (t *Target) authorize(ctx context.Context, app *rest.App, h *http.Client) (err error) {
	scope := func(at place.Address, to rest.Grant) (Scope, error) {
		token, err := app.Narrow(ctx, to)
		if err != nil {
			return Scope{}, fmt.Errorf("the token for the %s with %v: %w", at, to.Permissions, err)
		}
		url, _ := t.names.Target(at)
		return Scope{URL: url, Token: token, http: h}, nil
	}
	t.Organization, err = scope(place.Organization, rest.Grant{
		Repositories: []rest.Repository{t.RepositoryA, t.RepositoryB},
		Permissions:  map[string]string{"actions": "write", "contents": "read", "organization_self_hosted_runners": "write"},
	})
	if err != nil {
		return err
	}
	t.Repository, err = scope(place.RepositoryA, rest.Grant{
		Repositories: []rest.Repository{t.RepositoryA},
		Permissions:  map[string]string{"actions": "write", "administration": "write", "contents": "read"},
	})
	return err
}

// revoke ends each token that was made.
func (t *Target) revoke(ctx context.Context) error {
	var failed error
	if t.reader != nil {
		if err := t.reader.End(ctx); err != nil {
			failed = fmt.Errorf("the token that found the place still works: %w", err)
		}
	}
	for of, one := range map[string]Scope{"organization": t.Organization, "repository": t.Repository} {
		if one.Token.IsZero() {
			continue
		}
		if err := one.API().Revoke(ctx); err != nil {
			failed = errors.Join(failed, fmt.Errorf("the token of the %s still works: %w", of, err))
		}
	}
	return failed
}

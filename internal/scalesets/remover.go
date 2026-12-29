// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"errors"

	"github.com/rhobuild/runpool/v2/internal/runners"
)

// Found is what GitHub has of a scale set that is to go.
type Found struct {
	Row         // with the credential and the address by which GitHub was asked
	Set   Set   // as GitHub has it, when it is there
	There bool  // GitHub has it
	Other error // why the one that GitHub has by its name is another one, or nothing
}

// delete has GitHub delete a set that is there. Another one that has its name stays.
func (f Found) delete(ctx context.Context, g GitHub) error {
	if !f.There {
		return nil
	}
	return g.DeleteSet(ctx, f.Set.GitHubID)
}

// seek looks for the set of a row at GitHub. One that has only the name of the row, and was not made
// for it, is another one and stays: nothing here says whose it is.
func seek(ctx context.Context, g GitHub, r Row) (Found, error) {
	set, found, err := find(ctx, g, r)
	if err != nil || !found {
		return Found{Row: r}, err
	}
	if other := differs(set, r); other != nil && set.GitHubID != r.GitHubID && !madeFor(set, r) {
		return Found{Row: r, Other: other}, nil
	}
	return Found{Row: r, Set: set, There: true}, nil
}

// Remover finds scale sets that are to go, and deletes those of a machine that no Keeper keeps any more. It
// asks GitHub as a Keeper does, and by the same credentials.
type Remover struct{ as *Keeper }

// NewRemover takes the three as Parts has them.
func NewRemover(entries []Entry, github func(ctx context.Context, credential, url string) (GitHub, error), hold func(credential string) *runners.Hold) Remover {
	return Remover{New(Parts{Entries: entries, GitHub: github, Hold: hold, Passed: func(error) {}})}
}

// Find looks for the set of a row, and changes nothing. With an error nobody knows whether GitHub has
// it. A server that did not answer once is asked no more, or each set would wait for it as long.
func (r Remover) Find(ctx context.Context, row Row) (Found, error) {
	if r.as.silent[row.Target.Server] {
		return Found{Row: row}, errors.New("its server did not answer when it was asked for another one")
	}
	_, found, err := r.as.reach(ctx, row, r.as.wanted())
	return found, err
}

// Delete has GitHub delete what Find found of a set, by the credential that reached it. It comes once the
// runners of the set are over.
func (r Remover) Delete(ctx context.Context, f Found) error {
	g, err := r.as.ask(ctx, f.Credential, f.Target.URL)
	if err != nil {
		return err
	}
	return f.delete(ctx, g)
}

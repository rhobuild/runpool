// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"fmt"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/state/internal/sqlitedb"
)

// Target is what a scale set takes jobs from: a repository, an organization or an
// enterprise. Another name of it changes the URL alone, for all that is of it.
type Target struct {
	Server         string
	Scope          address.Scope
	GitHubID       int64  // 0 for an enterprise, of which GitHub gives none
	EnterpriseSlug string // the name in the URL of an enterprise, in any capitals, which stands for its id
	URL            string // as last seen
}

// validate refuses a target that does not say which one it is, since what is of it
// could be of any other.
func (t Target) validate() error {
	if t.Server == "" || t.URL == "" {
		return fmt.Errorf("a target has no server or no URL: %+v", t)
	}
	switch t.Scope {
	case address.Repository, address.Organization:
		if t.GitHubID < 1 || t.EnterpriseSlug != "" {
			return fmt.Errorf("a target that is no enterprise is known by its id of GitHub alone: %+v", t)
		}
		return nil
	case address.Enterprise:
		if t.GitHubID != 0 || t.EnterpriseSlug == "" {
			return fmt.Errorf("an enterprise is known by its slug alone: %+v", t)
		}
		return nil
	}
	return fmt.Errorf("a target is a repository, an organization or an enterprise, and not %q", t.Scope)
}

// saveTarget gives the row of a target, whose URL is from now on the one that it has
// here.
func (tx *Tx) saveTarget(t Target) (id int64, err error) {
	return tx.q.SaveTarget(tx.ctx, sqlitedb.SaveTargetParams{
		Server: t.Server, Scope: string(t.Scope), GitHubID: t.GitHubID, EnterpriseSlug: t.EnterpriseSlug, URL: t.URL})
}

func targetOf(row sqlitedb.Target) Target {
	return Target{Server: row.Server, Scope: address.Scope(row.Scope), GitHubID: row.GitHubID, EnterpriseSlug: row.EnterpriseSlug, URL: row.URL}
}

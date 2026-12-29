// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/labels"
)

// Resolve gives which sets the entries of one address and one credential want. It asks GitHub for the ids
// of the target and of its groups, once for all of them, or nobody when it is given why nobody can be
// asked. What is wanted has no id when GitHub did not say it, and then says why. The groups are all of the
// target.
func Resolve(ctx context.Context, by Reader, unasked error, at address.Address, entries []Entry, architecture string) (all []Wanted, groups []RunnerGroup, err error) {
	target := targetOf(at)
	err = unasked
	if err == nil && !target.known() {
		if target.GitHubID, err = by.TargetGitHubID(ctx); err == nil && !target.known() {
			err = errors.New("GitHub gave the address no id")
		}
	}
	if err == nil {
		groups, err = by.Groups(ctx)
	}
	failed := []error{err}
	for _, e := range entries {
		group, unread := RunnerGroup{Name: e.RunnerGroup}, errorInfoOf(err, GitHubFailing)
		if i := slices.IndexFunc(groups, e.names); i >= 0 {
			group = groups[i]
		} else if err == nil {
			unread = ErrorInfo{Code: GroupMissing, Message: fmt.Sprintf("there is no runner group %q", e.RunnerGroup)}
			failed = append(failed, errors.New(unread.Message))
		}
		all = append(all, e.wants(target, group, architecture, unread)...)
	}
	return all, groups, errors.Join(failed...)
}

// targetOf is the target of an address, with no id. That of an enterprise is known by its slug.
func targetOf(a address.Address) Target {
	t := Target{Server: a.Host, Scope: a.Scope, URL: a.URL}
	if a.Scope == address.Enterprise {
		t.EnterpriseSlug = a.Owner
	}
	return t
}

// names says whether a runner group is that of an entry.
func (e Entry) names(g RunnerGroup) bool {
	if e.RunnerGroup == "" {
		return g.Default
	}
	return labels.Fold(g.Name) == labels.Fold(e.RunnerGroup)
}

func (e Entry) wants(target Target, group RunnerGroup, architecture string, unread ErrorInfo) (all []Wanted) {
	for _, p := range e.Profiles {
		all = append(all, Wanted{Target: target, RunnerGroup: group, Profile: p.Name, Architecture: architecture,
			Labels: append([]string{p.Name}, p.Labels...), Credential: e.Credential, CacheVolume: e.CacheVolume, AcceptsPublic: e.AcceptsPublic, Unread: unread})
	}
	return all
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/labels"
)

// pair is one address with one credential, and the entries that have both.
type pair struct {
	address    address.Address
	credential string
	entries    []Entry
	wanted     []Wanted // with what GitHub said when it was last asked
	failures   int      // in a row
	asked      time.Time
	next       time.Time // when it is asked again
	rested     time.Time // until when its credential rests, as its sets say
}

// visit has GitHub hold what is wanted of a pair. What fails for one set stops no other, unless
// the others would meet the same. A set that another pair wants too is as Compare gives it for both.
func (k *Keeper) visit(ctx context.Context, p *pair) error {
	g, err := k.read(ctx, p)
	k.hears(p.address.Host, p.credential, err)
	failed := []error{err}
	rows, err := k.Book.ScaleSets(ctx)
	if err != nil {
		return errors.Join(append(failed, unsaid{fmt.Errorf("read the scale sets: %w", err)})...)
	}
	plan := Compare(k.wanted(), rows)
	for _, r := range plan.Same {
		plan.Make = append(plan.Make, r.Wanted)
	}
	for _, w := range plan.Make {
		if !slices.ContainsFunc(p.wanted, w.same) {
			continue
		}
		err := k.ensure(ctx, g, w, rows)
		failed = append(failed, err)
		if !k.hears(p.address.Host, p.credential, err) {
			break
		}
	}
	return errors.Join(failed...)
}

// read asks for the ids of a target and of its groups, once for all the entries of a pair, and
// gives who was asked.
func (k *Keeper) read(ctx context.Context, p *pair) (GitHub, error) {
	target := targetOf(p.address)
	var groups []RunnerGroup
	g, err := k.ask(ctx, p.credential, p.address.URL)
	if err == nil && !target.known() {
		if target.GitHubID, err = g.TargetGitHubID(ctx); err == nil && !target.known() {
			err = errors.New("GitHub gave the address no id")
		}
	}
	if err == nil {
		groups, err = g.Groups(ctx)
	}
	failed := []error{err}
	p.wanted = nil
	for _, e := range p.entries {
		group, unread := RunnerGroup{Name: e.RunnerGroup}, errorInfoOf(err, GitHubFailing)
		if i := slices.IndexFunc(groups, e.names); i >= 0 {
			group = groups[i]
		} else if err == nil {
			unread = ErrorInfo{Code: GroupMissing, Message: fmt.Sprintf("there is no runner group %q", e.RunnerGroup)}
			failed = append(failed, errors.New(unread.Message))
		}
		p.wanted = append(p.wanted, k.wants(e, target, group, unread)...)
	}
	return g, errors.Join(failed...)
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

func (k *Keeper) wants(e Entry, target Target, group RunnerGroup, unread ErrorInfo) (all []Wanted) {
	for _, p := range e.Profiles {
		all = append(all, Wanted{Target: target, RunnerGroup: group, Profile: p.Name, Architecture: k.Architecture,
			Labels: append([]string{p.Name}, p.Labels...), Credential: e.Credential, CacheVolume: e.CacheVolume, Unread: unread})
	}
	return all
}

// ask gives who asks GitHub about an address by a credential, unless that one rests.
func (k *Keeper) ask(ctx context.Context, credential, url string) (GitHub, error) {
	if time.Until(k.Hold(credential).Until()) > 0 {
		return nil, errResting
	}
	g, err := k.GitHub(ctx, credential, url)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errUnusable, err)
	}
	return g, nil
}

// hears reads in an error what holds for more than the call that it is of, and says whether to
// ask on. A server that did not answer is left alone until the next pass, or each question
// would wait for as long. When GitHub asks to wait, nothing more is asked by that credential for
// a time, whatever it is for. Each part of a pass that waits for GitHub comes through here.
func (k *Keeper) hears(server, credential string, err error) bool {
	k.goesOn()
	if failure, failed := errors.AsType[*Failure](err); failed && failure.Status == 0 {
		k.silent[server] = true
	}
	return !k.Hold(credential).Heard(err) && !k.silent[server]
}

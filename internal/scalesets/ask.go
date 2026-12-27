// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/address"
)

// target is one address with one credential, and the entries that have both.
type target struct {
	address    address.Address
	credential string
	entries    []Entry
	wanted     []Wanted // with what GitHub said when it was last asked
	failures   int      // in a row
	asked      time.Time
	next       time.Time // when it is asked again
}

// visit has GitHub hold what is wanted of a target. What fails for one set stops no other, unless
// the others would meet the same.
func (k *Keeper) visit(ctx context.Context, t *target) error {
	g, err := k.read(ctx, t)
	k.hears(t.address.Host, t.credential, err)
	failed := []error{err}
	rows, err := k.Book.Sets(ctx)
	if err != nil {
		return errors.Join(append(failed, fmt.Errorf("read the scale sets: %w", err))...)
	}
	plan := Compare(t.wanted, rows)
	for _, r := range plan.Same {
		plan.Make = append(plan.Make, r.Wanted)
	}
	for _, w := range plan.Make {
		err := k.ensure(ctx, g, w, rows)
		failed = append(failed, err)
		if !k.hears(t.address.Host, t.credential, err) {
			break
		}
	}
	return errors.Join(failed...)
}

// read asks for the numbers of a target, once for all its entries, and gives who was asked.
func (k *Keeper) read(ctx context.Context, t *target) (GitHub, error) {
	place := placeOf(t.address)
	var groups []Group
	g, err := k.ask(t.credential, t.address.URL)
	if err == nil && place.Number == "" {
		if place.Number, err = g.Number(ctx); err == nil && place.Number == "" {
			err = errors.New("GitHub gave the address no number")
		}
	}
	if err == nil {
		groups, err = g.Groups(ctx)
	}
	failed := []error{err}
	t.wanted = nil
	for _, e := range t.entries {
		group, unread := Group{Name: e.Group}, troubleOf(err, githubFailing)
		if i := slices.IndexFunc(groups, e.names); i >= 0 {
			group = groups[i]
		} else if err == nil {
			unread = Trouble{Code: groupMissing, Text: fmt.Sprintf("there is no runner group %q", e.Group)}
			failed = append(failed, errors.New(unread.Text))
		}
		t.wanted = append(t.wanted, k.wants(e, place, group, unread)...)
	}
	return g, errors.Join(failed...)
}

// placeOf is the place of an address, with no number but for an enterprise, which has its name.
func placeOf(a address.Address) Place {
	p := Place{Server: a.Host, Scope: a.Scope, URL: a.URL}
	if a.Scope == address.Enterprise {
		p.Number = a.Owner
	}
	return p
}

// names says whether a runner group is that of an entry.
func (e Entry) names(g Group) bool {
	if e.Group == "" {
		return g.Default
	}
	return strings.EqualFold(g.Name, e.Group)
}

func (k *Keeper) wants(e Entry, place Place, group Group, unread Trouble) (all []Wanted) {
	for _, p := range e.Profiles {
		all = append(all, Wanted{Place: place, Group: group, Profile: p.Name, Architecture: k.Architecture,
			Labels: append([]string{p.Name}, p.Labels...), Credential: e.Credential, Unread: unread})
	}
	return all
}

// ask gives who asks GitHub about an address by a credential, unless that one rests.
func (k *Keeper) ask(credential, url string) (GitHub, error) {
	if time.Until(k.Hold(credential).Until()) > 0 {
		return nil, errResting
	}
	g, err := k.GitHub(credential, url)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errUnusable, err)
	}
	return g, nil
}

// hears reads in an error what holds for more than the call that it is of, and says whether to
// ask on. A server that did not answer is left alone until the next pass, or each question
// would wait for as long. When GitHub asks to wait, nothing more is asked by that credential for
// a time, whatever it is for.
func (k *Keeper) hears(server, credential string, err error) bool {
	if failure, failed := errors.AsType[*Failure](err); failed && failure.Status == 0 {
		k.silent[server] = true
	}
	return !k.Hold(credential).Heard(err) && !k.silent[server]
}

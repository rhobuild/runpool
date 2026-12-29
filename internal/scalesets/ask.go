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

// read asks for what a pair wants, and gives who was asked.
func (k *Keeper) read(ctx context.Context, p *pair) (GitHub, error) {
	g, err := k.ask(ctx, p.credential, p.address.URL)
	p.wanted, err = Resolve(ctx, g, err, p.address, p.entries, k.Architecture)
	return g, err
}

// ask gives who asks GitHub about an address by a credential, unless that one rests.
func (p Parts) ask(ctx context.Context, credential, url string) (GitHub, error) {
	if time.Until(p.Hold(credential).Until()) > 0 {
		return nil, errResting
	}
	g, err := p.GitHub(ctx, credential, url)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errUnusable, err)
	}
	return g, nil
}

// Reader gives who reads there as a Keeper of these parts would ask, for whoever keeps nothing.
func (p Parts) Reader(ctx context.Context, credential, url string) (Reader, error) {
	return p.ask(ctx, credential, url)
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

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
	"github.com/rhobuild/runpool/v2/internal/runners"
)

// lapses ends what GitHub alone could end, when there is nobody left to ask. It takes away by
// itself a runner that has not connected for 14 days, so one that is gone from the machine for
// longer than that has left.
const lapses = 15 * 24 * time.Hour

// errUnreached is of a place about which no question can be asked.
var errUnreached = errors.New("the place cannot be reached")

// way is how GitHub is asked about a set that leaves.
type way struct {
	credential, url string // both empty while nothing reaches it
	failures        int    // in a row
	next            time.Time
}

// stay says which sets have a runner that the machine or GitHub may still have.
func (k *Keeper) stay(ctx context.Context) (map[int64]bool, error) {
	all, err := k.Book.Runners(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the runners: %w", err)
	}
	stay := map[int64]bool{}
	for _, r := range all {
		switch {
		case r.Gone.IsZero():
			stay[r.Set] = true
		case !r.Left.IsZero():
		case time.Since(r.Gone) < lapses:
			stay[r.Set] = true
		default:
			if err := k.Book.Left(ctx, r.ID); err != nil {
				return nil, fmt.Errorf("write down that a runner left GitHub: %w", err)
			}
		}
	}
	return stay, nil
}

// end takes a set that leaves one step on. It waits until none of its runners is left and its
// session is closed, then has GitHub delete it, and last ends its row, by which alone somebody
// knows whose it is. Its error is of the book alone.
func (k *Keeper) end(ctx context.Context, r Row, stays bool, wanted []Wanted) error {
	w := k.ways[r.ID]
	if w == nil {
		w = &way{}
		k.ways[r.ID] = w
	}
	r.Credential = w.credential
	if w.credential != "" {
		r.Place.URL = w.url
	}
	over := k.Pool.Close(r) && !stays
	if w.credential != "" && !over || time.Now().Before(w.next) || k.silent[r.Place.Server] {
		return nil
	}
	there := false
	g, r, err := k.reach(ctx, r, wanted)
	if err == nil {
		w.credential, w.url = r.Credential, r.Place.URL
		// Only now could the pool announce the zero of a set that it never served.
		if over = k.Pool.Close(r) && !stays; !over {
			w.failures = 0
			return k.note(ctx, r, Trouble{})
		}
		there, err = k.remove(ctx, g, r)
		k.hears(r.Place.Server, r.Credential, err)
	}
	if ctx.Err() != nil {
		return nil
	}
	// One that GitHub only fails to tell of may still be there.
	untold := errors.Is(err, errUnreached) || troubleOf(err, githubFailing).Code == credentialRefused
	if untold && !there && over && r.Trouble.Code == setLeft && time.Since(r.Trouble.Since) >= lapses {
		k.Log.Warn("a scale set is forgotten, and GitHub may still have it", "address", r.Place.URL, "name", r.Name, "error", err)
		err = nil
	}
	if err == nil {
		if err := k.Book.Delete(ctx, r.ID); err != nil {
			return fmt.Errorf("end the row of the scale set %s: %w", r.Name, err)
		}
		delete(k.ways, r.ID)
		k.tell(r.Name, nil)
		return nil
	}
	w.failures++
	w.next = time.Now().Add(runners.Wait(w.failures))
	k.tell(r.Name, err)
	// The time runs for as long as nobody reaches the place. It ends when GitHub says that it has
	// the set, and an answer that says nothing of the place neither begins nor ends it.
	t := troubleOf(err, githubFailing)
	if !there && (untold || r.Trouble.Code == setLeft) {
		t.Code = setLeft
	}
	return k.note(ctx, r, t)
}

// reach gives who asks GitHub about the place of a set that leaves, and the row with the
// credential and the address by which he does. The entries of that place come first. When none
// is left it is asked for at its last address, by each credential that is of its server: none
// ever goes to another one. The number says whether it is still that place.
func (k *Keeper) reach(ctx context.Context, r Row, wanted []Wanted) (GitHub, Row, error) {
	var ways []way
	for _, w := range wanted {
		if w.known() && w.at(r.Place) {
			ways = append(ways, way{credential: w.Credential, url: w.Place.URL})
		}
	}
	for _, w := range wanted {
		if w.Place.Server == r.Place.Server {
			ways = append(ways, way{credential: w.Credential, url: r.Place.URL})
		}
	}
	err := fmt.Errorf("%w: the configuration has no credential for its server", errUnreached)
	for i, w := range ways {
		if slices.Contains(ways[:i], w) || k.silent[r.Place.Server] {
			continue
		}
		var g GitHub
		if g, err = k.ask(w.credential, w.url); err == nil {
			err = isAt(ctx, g, r.Place)
			k.hears(r.Place.Server, w.credential, err)
		}
		if err == nil {
			r.Credential, r.Place.URL = w.credential, w.url
			return g, r, nil
		}
	}
	return nil, r, err
}

// isAt gives an error unless GitHub says that a place is still the one that it was.
func isAt(ctx context.Context, g GitHub, p Place) error {
	if p.Scope == address.Enterprise { // It has no number, and whoever may read its groups reaches it.
		_, err := g.Groups(ctx)
		return err
	}
	number, err := g.Number(ctx)
	if err == nil && !strings.EqualFold(number, p.Number) {
		err = fmt.Errorf("%w: its address is of another one now", errUnreached)
	}
	return err
}

// remove deletes the set of a row at GitHub, and says after a failure whether it is there. One
// that has only the name of the row, and was not made for it, stays: nothing here says whose it is.
func (k *Keeper) remove(ctx context.Context, g GitHub, r Row) (there bool, err error) {
	set, found, err := find(ctx, g, r)
	if err != nil || !found {
		return false, err
	}
	if other := differs(set, r); other != nil && set.Number != r.Number && !madeFor(set, r) {
		k.unknown(r, other)
		return false, nil
	}
	err = g.DeleteSet(ctx, set.Number)
	return err != nil, err
}

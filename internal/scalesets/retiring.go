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
	"github.com/rhobuild/runpool/v2/internal/runners"
)

// lapses ends what GitHub alone could end, when there is nobody left to ask. It takes away by
// itself a runner that has not connected for 14 days, so one that was removed from the machine
// for longer than that is absent there.
const lapses = 15 * 24 * time.Hour

// errUnreached is of a target about which no question can be asked.
var errUnreached = errors.New("the target cannot be reached")

// way is how GitHub is asked about a set that is retiring.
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
		case r.RemovedAt.IsZero():
			stay[r.ScaleSetID] = true
		case !r.AbsentAtGitHubSince.IsZero():
		case time.Since(r.RemovedAt) < lapses:
			stay[r.ScaleSetID] = true
		default:
			if err := k.Book.RecordRunnerAbsent(ctx, r.ID); err != nil {
				return nil, fmt.Errorf("write down that GitHub has no such runner: %w", err)
			}
		}
	}
	return stay, nil
}

// end takes a set that is retiring one step on. It waits until none of its runners is left and its
// session is closed, then has GitHub delete it, and last writes it down as retired, since by its
// row alone somebody knows whose it is. Its error is of the book alone.
func (k *Keeper) end(ctx context.Context, r Row, stays bool, wanted []Wanted) error {
	w := k.ways[r.ID]
	if w == nil {
		w = &way{}
		k.ways[r.ID] = w
	}
	r.Credential = w.credential
	if w.credential != "" {
		r.Target.URL = w.url
	}
	over := k.Pool.Close(r) && !stays
	if w.credential != "" && !over || time.Now().Before(w.next) || k.silent[r.Target.Server] {
		return nil
	}
	there := false
	g, found, err := k.reach(ctx, r, wanted)
	if err == nil {
		r = found.Row
		w.credential, w.url = r.Credential, r.Target.URL
		// Only now could the pool announce the zero of a set that it never served.
		if over = k.Pool.Close(r) && !stays; !over {
			w.failures = 0
			k.tell(r.Name, nil)
			return k.note(ctx, r, ErrorInfo{})
		}
		there, err = k.remove(ctx, g, found)
		k.hears(r.Target.Server, r.Credential, err)
	}
	if ctx.Err() != nil {
		return nil
	}
	untold := Unreachable(err)
	if untold && !there && over && r.ErrorInfo.Code == SetOrphaned && time.Since(r.ErrorInfo.Since) >= lapses {
		k.Log.Warn("a scale set is given up, and GitHub may still have it", append(logged(err), "address", r.Target.URL, "name", r.Name)...)
		err = nil
	}
	if err == nil {
		if err := k.Book.MarkScaleSetRetired(ctx, r.ID); err != nil {
			return fmt.Errorf("write down that the scale set %s is retired: %w", r.Name, err)
		}
		delete(k.ways, r.ID)
		k.tell(r.Name, nil)
		return nil
	}
	w.failures++
	w.next = time.Now().Add(runners.Wait(w.failures))
	k.tell(r.Name, err)
	// The time runs for as long as nobody reaches the target. It ends when GitHub says that it has
	// the set, and an answer that says nothing of the target neither begins nor ends it.
	info := errorInfoOf(err, GitHubFailing)
	if !there && (untold || r.ErrorInfo.Code == SetOrphaned) {
		info.Code = SetOrphaned
	}
	return k.note(ctx, r, info)
}

// reach looks for a set that is to go, and gives who asks GitHub about its target. In the row that it
// gives are the credential and the address by which he does. The entries of that target come first.
// When none is left it is asked for at its last address, by each credential that is of its server:
// none ever goes to another one. The id says whether it is still that target. Whoever reads that may
// have no right to its sets, so a credential reaches it once GitHub answers about the set itself.
func (k *Keeper) reach(ctx context.Context, r Row, wanted []Wanted) (GitHub, Found, error) {
	var ways []way
	for _, w := range wanted {
		if w.known() && w.at(r.Target) {
			ways = append(ways, way{credential: w.Credential, url: w.Target.URL})
		}
	}
	for _, w := range wanted {
		if w.Target.Server == r.Target.Server {
			ways = append(ways, way{credential: w.Credential, url: r.Target.URL})
		}
	}
	why := fmt.Errorf("%w: the configuration has no credential for its server", errUnreached)
	for i, w := range ways {
		if slices.Contains(ways[:i], w) || k.silent[r.Target.Server] {
			continue
		}
		var found Found
		g, err := k.ask(ctx, w.credential, w.url)
		if err == nil {
			if err = isAt(ctx, g, r.Target); err == nil {
				by := r
				by.Credential, by.Target.URL = w.credential, w.url
				found, err = seek(ctx, g, by)
			}
			k.hears(r.Target.Server, w.credential, err)
		}
		if err == nil {
			return g, found, nil
		}
		if Unreachable(why) { // One that only failed may reach it later, whatever is said to another one.
			why = err
		}
	}
	return nil, Found{Row: r}, why
}

// Unreachable says whether an error is of a target that nobody can ask about by a credential. One
// that GitHub only fails to tell of may still be there.
func Unreachable(err error) bool {
	return errors.Is(err, errUnreached) || errorInfoOf(err, GitHubFailing).Code == CredentialRefused
}

// isAt gives an error unless GitHub says that a target is still the one that it was.
func isAt(ctx context.Context, g GitHub, t Target) error {
	if t.Scope == address.Enterprise { // It has no id, and whoever may read its groups reaches it.
		_, err := g.Groups(ctx)
		return err
	}
	githubID, err := g.TargetGitHubID(ctx)
	if err == nil && githubID != t.GitHubID {
		err = fmt.Errorf("%w: its address is of another one now", errUnreached)
	}
	return err
}

// remove deletes a set that was found at GitHub, and says after a failure that it is there.
func (k *Keeper) remove(ctx context.Context, g GitHub, f Found) (there bool, err error) {
	if f.Other != nil {
		k.unknown(f.Row, f.Other)
	}
	if !f.There {
		return false, nil
	}
	err = g.DeleteSet(ctx, f.Set.GitHubID)
	return err != nil, err
}

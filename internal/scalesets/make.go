// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package scalesets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/address"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runners"
)

// tries is how many names are tried in one pass when GitHub has another set by each of them. The
// next pass goes on from there.
const tries = 100

// ensure has GitHub hold a set that is wanted, and has it served. The row comes first, so a set
// whose answer was lost is found by its name. The rows are those of before.
func (k *Keeper) ensure(ctx context.Context, g GitHub, w Wanted, rows []Row) error {
	for range tries {
		r, err := k.writes(ctx, w)
		if err != nil {
			return err
		}
		r.Credential, r.CacheVolume, r.AcceptsPublic = w.Credential, w.CacheVolume, w.AcceptsPublic
		set, found, err := find(ctx, g, r)
		if err != nil {
			return k.fails(ctx, r, err)
		}
		// GitHub was asked for a row of before, and may have made this one for it.
		before := slices.ContainsFunc(rows, func(b Row) bool { return b.ID == r.ID })
		other, same := differs(set, r), set.GitHubID == r.GitHubID
		switch {
		case r.has(set):
			return k.serves(ctx, r, set)
		case r.State == Serving && !same:
			// GitHub does not have it any more, and its runners may go on with their jobs. They stay with
			// this row: held against the number of another set, they would keep its jobs from a runner.
		case !found:
			return k.create(ctx, g, r)
		case r.State == Failed && same:
			return k.drop(ctx, g, r) // It could not be deleted when it was made.
		case before && !same && madeFor(set, r):
			return k.undo(ctx, g, r, set, other)
		}
		// Somebody changed it or deleted it. Or it has only the name of the row, as after somebody went
		// back to a copy of the store, whose names begin again: that one is left as it is, since nothing
		// here says who has it.
		if err := k.Book.RetireScaleSet(ctx, r.ID); err != nil {
			return unsaid{fmt.Errorf("retire the scale set %s: %w", r.Name, err)}
		}
		if before {
			continue
		}
		// GitHub was never asked for this row. It is over at once, or the set would be looked for
		// as one that was made for it.
		k.unknown(r, other)
		if err := k.Book.MarkScaleSetRetired(ctx, r.ID); err != nil {
			return unsaid{fmt.Errorf("write down that the scale set %s is retired: %w", r.Name, err)}
		}
	}
	return unsaid{fmt.Errorf("GitHub has another scale set by each of %d names for %s", tries, w.Profile)}
}

// writes gives the row of a set that is wanted, with its target and its group as GitHub last told of them.
func (k *Keeper) writes(ctx context.Context, w Wanted) (Row, error) {
	r, err := k.Book.EnsureScaleSet(ctx, w)
	if err != nil {
		return Row{}, unsaid{fmt.Errorf("write down a scale set of %s: %w", w.Profile, err)}
	}
	return r, nil
}

// has says whether what GitHub has is the set of a row, as that one asks for it. One that serves is known
// by its id too, since its runners are of that one.
func (r Row) has(set Set) bool {
	return differs(set, r) == nil && (r.State != Serving || set.GitHubID == r.GitHubID)
}

// Has says whether GitHub has the set of a row as that one asks for it. A Keeper goes on with it then,
// and makes one otherwise.
func Has(ctx context.Context, by Reader, r Row) (bool, error) {
	set, _, err := find(ctx, by, r)
	return err == nil && r.has(set), err
}

// find looks for the set of a row, by its id and then by its name: one that was made again may
// have another id than the row.
func find(ctx context.Context, g Reader, r Row) (Set, bool, error) {
	if r.GitHubID != 0 {
		if set, found, err := g.SetByID(ctx, r.GitHubID); err != nil || found {
			return set, found, err
		}
	}
	return g.SetNamed(ctx, r.RunnerGroup.GitHubID, r.Name)
}

// madeFor says whether GitHub can have made a set for a row though it is not as the row asks: with
// fewer labels, or with its name in their place, as an Enterprise Server that takes none.
func madeFor(set Set, r Row) bool {
	return labels.Set{Labels: append([]string{r.Name}, r.Labels...)}.Holds(set.Labels)
}

// unknown logs a set that has the name of a row and was not made for it.
func (k *Keeper) unknown(r Row, other error) {
	k.Log.Warn("GitHub has a scale set that this store does not know", "address", r.Target.URL, "name", r.Name, "error", other)
}

// differs says why a set of GitHub is not the one that a row asks for, or nothing when it is. What
// somebody else wrote there is quoted, since a terminal would obey it.
func differs(set Set, r Row) error {
	switch {
	case !strings.EqualFold(set.Name, r.Name):
		return fmt.Errorf("it is called %q now", set.Name)
	case set.RunnerGroupGitHubID != r.RunnerGroup.GitHubID:
		return errors.New("it is in another runner group")
	case set.Updates:
		return errors.New("its runners may update themselves")
	case !alike(set.Labels, r.Labels):
		text := fmt.Sprintf("it has the labels %q and not %q", set.Labels, r.Labels)
		if !address.GitHubRuns(r.Target.Server) {
			text += ". GitHub Enterprise Server gives a set its name for its one label before 3.18, and up to 3.20 " +
				"until its administrator turns on DistributedTask.AllowRunnerScaleSetCustomLabels"
		}
		return errors.New(text)
	}
	return nil
}

// create asks GitHub for a set that it does not have. After a refusal there is none. After any
// other failure there may be one, which is looked for at once by its name.
func (k *Keeper) create(ctx context.Context, g GitHub, r Row) error {
	set, err := g.MakeSet(ctx, r.RunnerGroup.GitHubID, r.Name, r.Labels)
	if err != nil && set.GitHubID == 0 {
		failure, failed := errors.AsType[*Failure](err)
		_, rests := errors.AsType[*runners.Limited](err)
		switch {
		case rests:
			return k.fails(ctx, r, err)
		case failed && failure.Status == 404:
			// GitHub has just looked for the set by this credential, so what is not there is the
			// group. The groups are read again before the next try.
			return errors.Join(err, k.note(ctx, r, ErrorInfo{Code: GroupMissing, Message: err.Error()}))
		case failed && failure.Status >= 400 && failure.Status < 500:
			info := errorInfoOf(err, SetRefused)
			if err := k.Book.FailScaleSet(ctx, r.ID, info.Code, info.Message); err != nil {
				return unsaid{fmt.Errorf("write down that the scale set %s failed: %w", r.Name, err)}
			}
			return err
		}
		again, found, untold := g.SetNamed(ctx, r.RunnerGroup.GitHubID, r.Name)
		if untold != nil {
			// What holds now is what this one says.
			return k.fails(ctx, r, fmt.Errorf("the making said: %s; and then: %w", err.Error(), untold))
		}
		if !found {
			return k.fails(ctx, r, err)
		}
		set, err = again, nil
	}
	if other := differs(set, r); other != nil {
		err = other
	}
	if err != nil {
		return k.undo(ctx, g, r, set, err)
	}
	return k.serves(ctx, r, set)
}

// undo is of a set that GitHub made otherwise than it was asked. Its id is written down
// before it is deleted, so that one that stays is known for ours.
func (k *Keeper) undo(ctx context.Context, g GitHub, r Row, set Set, why error) error {
	err := fmt.Errorf("the scale set %s was made otherwise than asked: %w", r.Name, why)
	if err := k.Book.FailScaleSetMadeOtherwise(ctx, r.ID, set.GitHubID, SetRefused, err.Error()); err != nil {
		return unsaid{fmt.Errorf("write down that GitHub has the scale set %s: %w", r.Name, err)}
	}
	r.GitHubID = set.GitHubID
	k.tell(r.Name, err)
	return k.drop(ctx, g, r)
}

// serves writes down that GitHub has a set as it is wanted, and has it served.
func (k *Keeper) serves(ctx context.Context, r Row, set Set) error {
	if r.State != Serving {
		if err := k.Book.MarkScaleSetServing(ctx, r.ID, set.GitHubID); err != nil {
			return unsaid{fmt.Errorf("write down that GitHub has the scale set %s: %w", r.Name, err)}
		}
		r.State, r.GitHubID = Serving, set.GitHubID
	}
	k.tell(r.Name, nil)
	k.Pool.Serve(r)
	return k.note(ctx, r, ErrorInfo{})
}

// drop deletes a set of a row that failed, which was never served.
func (k *Keeper) drop(ctx context.Context, g GitHub, r Row) error {
	if err := g.DeleteSet(ctx, r.GitHubID); err != nil {
		return fmt.Errorf("delete the scale set %s, which was made otherwise than asked: %w", r.Name, err)
	}
	return nil
}

// fails keeps why GitHub does not have a set as it is wanted, or did not say it.
func (k *Keeper) fails(ctx context.Context, r Row, err error) error {
	return errors.Join(err, k.note(ctx, r, errorInfoOf(err, GitHubFailing)))
}

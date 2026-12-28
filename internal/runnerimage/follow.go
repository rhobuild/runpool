// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"
)

const (
	// asks is how long what a registry said of a tag is taken for true.
	asks = time.Hour
	// rests is how long an image that failed is left before it is tried again.
	rests = 24 * time.Hour
	// mostFailures is how many starts in a row may fail before the previous image takes over.
	mostFailures = 3
)

// step does the next thing for a reference, and says whether the book changed, after which it is
// to be called again. What needs no change of the book comes first, so that a book that refuses
// them keeps no image from being here.
func (k *Keeper) step(ctx context.Context, f *followed, has rows, seen sights) (changed bool, err error) {
	f.forget(has)
	for _, r := range []*Row{has.current, has.previous, has.candidate} {
		if r == nil {
			continue
		}
		if err := k.see(ctx, r.ID, seen); err != nil {
			return false, err
		}
		if seen.here(r.Digest) {
			f.aim(r.Digest).had()
		}
	}
	defer k.publish(f, has, seen)
	k.restore(f, has, seen)
	k.prove(f, has, seen)
	for _, does := range []func(context.Context, *followed, rows, sights) (bool, error){k.judge, k.goBack, k.follow, k.claim, k.note} {
		if changed, err := does(ctx, f, has, seen); changed || err != nil {
			return changed, err
		}
	}
	return false, nil
}

// restore has the current image here again when somebody removed it, and then the way back. That
// one does not wait for a current image that cannot be had.
func (k *Keeper) restore(f *followed, has rows, seen sights) {
	for _, r := range []*Row{has.current, has.previous} {
		if r == nil || !seen.gone(r.Digest) {
			continue
		}
		k.pull(f, r)
		if a := f.aim(r.Digest); a.pull.failures == 0 && a.cuts == 0 {
			return
		}
	}
}

// prove has the image that serves checked as each profile that it did not pass as since this program
// began: what a profile gives to its jobs is read at the start, and may be another thing by now. After it comes
// the one that the reference has now, which may be what mends it. The way back is checked as those as which this
// machine could not check either. What failed there as any other one counts no more.
func (k *Keeper) prove(f *followed, has rows, seen sights) {
	var all []wanted
	for _, r := range []*Row{has.current, has.candidate, has.previous} {
		if r == nil || !seen.here(r.Digest) {
			continue
		}
		now := r == has.current || f.now == r.Digest || r == has.candidate && f.now == "" && f.ask.wrong.Code != ""
		for _, profile := range f.profiles {
			switch c := f.aim(r.Digest).as(profile); {
			case now || r == has.previous && f.unknown(has, seen, profile):
				all = append(all, wanted{r, profile})
			case r == has.previous && c.wrong.Code != "":
				c.unknown()
			}
		}
	}
	k.check(f, seen, all)
}

// unknown says whether nobody knows if the jobs of a profile work in the image in force or in the one that is to
// take its place, since this machine does not have the first or could not check one of them.
func (f *followed) unknown(has rows, seen sights, profile string) bool {
	return has.current == nil || !seen.here(has.current.Digest) || slices.ContainsFunc([]*Row{has.current, has.candidate, has.failed}, func(r *Row) bool {
		return r != nil && f.aim(r.Digest).as(profile).wrong.Code == ImageUnchecked
	})
}

// replaces says whether an image may take the place of the one in force: it serves a profile, it was checked
// as each of them, and none loses by it the only image in which its jobs are known to work, since this
// machine could not check it as that one. After it back is the way back, or there is none.
func (f *followed) replaces(a *aim, now, back *Row) bool {
	works := func(r *Row, profile string) bool { return r != nil && f.aim(r.Digest).as(profile).passed }
	return a.runner != "" && f.tried(a) && !slices.ContainsFunc(f.profiles, func(profile string) bool {
		c := a.as(profile)
		return !c.passed && !c.refuses() && works(now, profile) && !works(back, profile)
	})
}

// judge writes down what the checks of an image said, or a pull that brought what cannot serve. The
// steps after it wait until the book took it, so no other check is begun.
//
// An image comes into force once it may take the place of the one of before. When there is none of before, it
// does as soon as it serves one profile.
func (k *Keeper) judge(ctx context.Context, f *followed, has rows, seen sights) (changed bool, err error) {
	alone := true
	for _, r := range []*Row{has.current, has.previous} {
		alone = alone && (r == nil || !seen.here(r.Digest))
		// It passed before, so what its pull brought now is another one.
		if r == nil || f.aim(r.Digest).unfit == nil {
			continue
		}
		a := f.aim(r.Digest)
		k.tell(r.ID, &a.pull, ImageMissing, a.unfit)
		a.unfit = nil
	}
	for _, r := range []*Row{has.candidate, has.failed} {
		if r == nil {
			continue
		}
		a := f.aim(r.Digest)
		if a.runner != "" && alone || f.replaces(a, has.current, cmp.Or(has.previous, has.current)) {
			return true, k.enforce(ctx, r, a.runner)
		}
		unfit := cmp.Or(a.unfit, f.unfit(a))
		if unfit == nil {
			continue
		}
		if err := k.Book.FailImage(ctx, r.ID, ErrorInfo{ImageRefused, unfit.Error()}); err != nil {
			return false, fmt.Errorf("write down what its check said: %w", err)
		}
		if a.unfit != nil {
			k.warn(r.ID, &a.pull, ImageRefused, unfit)
		}
		a.unfit = nil
		a.rest(rests)
		return true, nil
	}
	return false, nil
}

// goBack leaves a current image whose starts fail for the one before it, which finished a job. With
// none to go back to it stays: its failures are told with the scale sets that it cannot serve.
func (k *Keeper) goBack(ctx context.Context, f *followed, has rows, seen sights) (changed bool, err error) {
	if has.current == nil || has.previous == nil || has.current.StartFailures < mostFailures || !seen.here(has.previous.Digest) {
		return false, nil
	}
	f.aim(has.current.Digest).rest(rests) // the book may take it, and its answer be lost
	why := fmt.Sprintf("%d runners in a row did not start in it, so the image before it serves", has.current.StartFailures)
	if err := k.Book.ReturnToPreviousImage(ctx, has.current.ID, ErrorInfo{StartFailing, why}); err != nil {
		return false, fmt.Errorf("go back to the image before: %w", err)
	}
	k.Log.Warn("an image that was in force is left for the one before it", "image", has.current.Reference,
		"digest", has.current.Digest, "code", StartFailing, "error", why, "before", has.previous.Digest)
	return true, nil
}

// follow brings the reference to the digest that it has now: here, checked and in force.
func (k *Keeper) follow(ctx context.Context, f *followed, has rows, seen sights) (changed bool, err error) {
	if f.digest == "" && k.asks(f, has, seen) {
		return false, nil
	}
	digest := f.now
	for _, r := range []*Row{has.candidate, has.failed} { // while the registry says nothing
		if r != nil {
			digest = cmp.Or(digest, r.Digest)
		}
	}
	if digest == "" {
		return false, nil
	}
	r := has.of(digest)
	if r == nil || has.outdated(r) {
		return k.propose(ctx, f.id(digest), has, seen)
	}
	switch a := f.aim(digest); r.State {
	case Candidate, Previous:
		switch {
		case seen.gone(digest):
			k.pull(f, r)
		case !seen.here(digest):
		case r.State == Previous && f.replaces(a, has.current, nil):
			return true, k.enforce(ctx, r, a.runner)
		}
	case Failed:
		return false, k.retry(ctx, f, r, seen)
	case Current, Retiring:
	}
	return false, nil
}

// asks has the registry say which digest a tag has now, when it is time, and says whether its
// answer is to be waited for. What is on its way to be in force gets there first: a tag that
// moves more often than one is pulled and checked would never have one in force.
func (k *Keeper) asks(f *followed, has rows, seen sights) (waits bool) {
	if f.ask.work != nil {
		return true
	}
	if has.candidate != nil {
		a := f.aim(has.candidate.Digest)
		if a.pull.work != nil || a.checking() || f.now == has.candidate.Digest && k.wrongWith(f, has.candidate, seen).Code == "" {
			return false
		}
	}
	if !k.reaches(f, f.id(f.now), &f.ask, k.unanswered(f)) {
		return false
	}
	k.askDigest(f)
	return true
}

// propose writes down which digest a reference has now, before anything is done with it.
func (k *Keeper) propose(ctx context.Context, id ID, has rows, seen sights) (changed bool, err error) {
	if k.removing(id.name()) {
		return false, nil // only once that has ended is it known what is here
	}
	if err := k.see(ctx, id, seen); err != nil {
		return false, err
	}
	if !seen.here(id.Digest) && !seen.gone(id.Digest) {
		return false, nil
	}
	preexisting := (seen.here(id.Digest) || seen.somebodys(id.Digest)) && !has.ours[id.Digest]
	if err := k.Book.ProposeImage(ctx, id, preexisting); err != nil {
		return false, fmt.Errorf("write down that its digest is %s: %w", id.Digest, err)
	}
	return true, nil
}

// enforce puts an image in force, since its check passed.
func (k *Keeper) enforce(ctx context.Context, r *Row, runner string) error {
	if err := k.Book.PassImage(ctx, r.ID, runner); err != nil {
		return fmt.Errorf("write down that its check passed: %w", err)
	}
	k.Log.Info("new runners begin in an image that passed its check", "image", r.Reference, "digest", r.Digest, "runner", runner)
	return nil
}

// retry has an image that failed tried again, a day after it last did. One that was refused is tried
// at each start too: another controller may ask an image for less.
func (k *Keeper) retry(ctx context.Context, f *followed, r *Row, seen sights) error {
	a := f.aim(r.Digest)
	if a.until.IsZero() && r.Code != ImageRefused { // its starts failed before this program began
		a.rest(rests - time.Since(r.TriedAt))
	}
	if !k.due(a.until) {
		return nil
	}
	if err := k.see(ctx, r.ID, seen); err != nil {
		return err
	}
	if seen.gone(r.Digest) {
		k.pull(f, r)
	} else if seen.here(r.Digest) {
		var all []wanted
		for _, profile := range f.profiles {
			all = append(all, wanted{r, profile})
		}
		k.check(f, seen, all)
	}
	return nil
}

// claim has the image of a row be Runpool's once the machine does not have the one that was
// somebody's, since what comes in its place is what Runpool pulls.
func (k *Keeper) claim(ctx context.Context, _ *followed, has rows, seen sights) (changed bool, err error) {
	for _, r := range []*Row{has.current, has.previous, has.candidate, has.failed} {
		if r == nil || !r.Preexisting || !seen.gone(r.Digest) || seen.somebodys(r.Digest) {
			continue
		}
		if err := k.Book.ClaimImage(ctx, r.ID); err != nil {
			return false, fmt.Errorf("write down that the machine has %s no more: %w", r.Digest, err)
		}
		return true, nil
	}
	return false, nil
}

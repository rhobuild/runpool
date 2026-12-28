// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage

import (
	"cmp"
	"context"
	"fmt"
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
	if has.current != nil { // it passed, by whichever reference, so a check that goes on is for nothing
		check := &f.aim(has.current.Digest).check
		check.leave()
		check.well()
	}
	defer k.publish(f, has, seen)
	k.restore(f, has, seen)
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

// judge writes down what a check said, or a pull that brought what cannot serve. The steps after it
// wait until the book took it, so no other check is begun.
func (k *Keeper) judge(ctx context.Context, f *followed, has rows, _ sights) (changed bool, err error) {
	for digest, a := range f.aims {
		if a.verdict == nil {
			continue
		}
		r, v := has.of(digest), *a.verdict
		switch {
		case r.State == Current || r.State == Previous:
			// It passed before, so what its pull brought now is another one. With no reason it is in
			// force already, though the book gave an error.
			if a.verdict = nil; v.unfit != nil {
				k.tell(r.ID, &a.pull, imageMissing, v.unfit)
			}
			continue
		case v.unfit != nil:
			err = k.Book.FailImage(ctx, r.ID, ErrorInfo{imageRefused, v.unfit.Error()})
		default:
			err = k.Book.PassImage(ctx, r.ID, v.runnerVersion)
		}
		if err != nil {
			return false, fmt.Errorf("write down what its check said: %w", err)
		}
		a.verdict = nil
		if v.unfit != nil {
			a.rest(rests)
			k.warn(r.ID, &a.check, imageRefused, v.unfit)
		} else {
			k.Log.Info("new runners begin in an image that passed its check", "image", r.Reference, "digest", digest, "runner", v.runnerVersion)
		}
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
	if err := k.Book.ReturnToPreviousImage(ctx, has.current.ID, ErrorInfo{startFailing, why}); err != nil {
		return false, fmt.Errorf("go back to the image before: %w", err)
	}
	k.Log.Warn("an image that was in force is left for the one before it", "image", has.current.Reference,
		"digest", has.current.Digest, "code", startFailing, "error", why, "before", has.previous.Digest)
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
	switch r.State {
	case Candidate, Previous:
		runner, passed := has.elsewhere[digest]
		switch {
		case seen.gone(digest):
			k.pull(f, r)
		case !seen.here(digest):
		case r.Passed || passed:
			return k.enforce(ctx, r, runner)
		default:
			k.check(f, r, seen[digest].image)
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
		if a.pull.work != nil || a.check.work != nil || f.now == has.candidate.Digest && k.wrongWith(f, has.candidate, seen).Code == "" {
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

// enforce has runners begin in an image that needs no check. It passed one, and its name has it
// again, or that was the last thing that was kept. Or it passed by another reference, with the
// runner that is given: the same bytes on the same machine.
func (k *Keeper) enforce(ctx context.Context, r *Row, runner string) (changed bool, err error) {
	if r.Passed {
		err = k.Book.MakeImageCurrent(ctx, r.ID)
	} else {
		err = k.Book.PassImage(ctx, r.ID, runner)
	}
	if err != nil {
		return false, fmt.Errorf("put %s in force: %w", r.Digest, err)
	}
	k.Log.Info("new runners begin in an image that had passed its check", "image", r.Reference, "digest", r.Digest)
	return true, nil
}

// retry has an image that failed tried again, a day after it last did. One that was refused is tried
// at each start too: that may be for the variables or the files of a profile, which are read there.
func (k *Keeper) retry(ctx context.Context, f *followed, r *Row, seen sights) error {
	a := f.aim(r.Digest)
	if a.until.IsZero() && r.Code != imageRefused { // its starts failed before this program began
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
		k.check(f, r, seen[r.Digest].image)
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

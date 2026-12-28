// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
)

// Why an image is not as the configuration asks, for a program that reads the state.
const (
	// ImageMissing is of an image that the machine does not have and could not get, with no other
	// one of its reference that serves. The text names its registry.
	ImageMissing = "image_missing"
	// ImageRefused is of an image that did not pass its check as any profile: it lacks what a job needs.
	ImageRefused = "image_refused"
	// ImageUnchecked is of an image of which nobody knows whether it serves a profile: its check
	// failed, or the engine did not say whether it is here, and neither is a fault of the image.
	ImageUnchecked = "image_unchecked"
	// ProfileInvalid is of an image in which no job of any profile works, by what the profiles ask or
	// give. Of one that serves others it is said for the profile alone, also when that one lacks there what
	// the others give.
	ProfileInvalid = "profile_invalid"
	// StartFailing is of an image that was in force and whose starts failed.
	StartFailing = "start_failing"
	// RegistryFailing is of a reference of which an image serves on, though its registry does not
	// say whether the tag has another one, or does not give that one.
	RegistryFailing = "registry_failing"
	// DiskLow is of an image that is not pulled, since its disk has no room or got low by its pulls.
	DiskLow = "disk_low"
)

var errLow = errors.New("the disk of the images is low, so none is pulled")

// told has the reasons of one trouble that were logged. It may come back at each try for days,
// by turns for one reason and for another, and each is logged once.
type told []string

// mostTold is how many reasons of one trouble are logged. A text that has another number at
// each try would have no end.
const mostTold = 10

func (t *told) news(err error) bool {
	if len(*t) == mostTold || slices.Contains(*t, err.Error()) {
		return false
	}
	*t = append(*t, err.Error())
	return true
}

// and has two errors in one line.
func and(before, err error) error {
	if before == nil {
		return err
	}
	return fmt.Errorf("%w; %w", before, err)
}

// tell keeps what failed last of a try, and logs it.
func (k *Keeper) tell(id ID, t *try, code string, err error) {
	t.wrong = ErrorInfo{code, err.Error()}
	k.warn(id, t, code, err)
}

// warn logs each reason once until the try goes well.
func (k *Keeper) warn(id ID, t *try, code string, err error) {
	if t.told.news(err) {
		k.Log.Warn("an image is not as the configuration asks", "image", id.Reference, "digest", id.Digest, "code", code, "error", err)
	}
}

// wrongWith says what is wrong with an image that has not failed, by what is so now. What an
// earlier controller said holds until somebody tried again, or this one has said something else.
func (k *Keeper) wrongWith(f *followed, r *Row, seen sights) ErrorInfo {
	a := f.aim(r.Digest)
	idle := r.State == Previous && f.now != "" && f.now != r.Digest // The way back is checked only when it is needed.
	before := func(codes ...string) ErrorInfo {
		if slices.Contains(codes, r.Code) {
			return r.ErrorInfo
		}
		return ErrorInfo{}
	}
	switch {
	case seen.gone(r.Digest) && k.free == 0:
		return ErrorInfo{DiskLow, errLow.Error()}
	case seen.gone(r.Digest) && a.pull.work != nil && a.pull.wrong.Code == DiskLow:
		return ErrorInfo{} // It is pulled again, since there is room.
	case seen.gone(r.Digest) && a.pull.wrong.Code != "":
		return a.pull.wrong
	case seen.gone(r.Digest):
		return before(ImageMissing, RegistryFailing)
	case !seen.here(r.Digest):
		return ErrorInfo{ImageUnchecked, "the engine does not say whether it is here: " + seen[r.Digest].err.Error()}
	case f.checkWrong(a).Code != "":
		return f.checkWrong(a)
	case !idle && a.noted.Code == "" && a.runner == "" && !f.tried(a) && before(ImageUnchecked, ImageRefused, ProfileInvalid).Code != "":
		return r.ErrorInfo
	case r.State == Current && f.ask.wrong.Code != "":
		return ErrorInfo{RegistryFailing, f.ask.wrong.Message}
	case r.State == Current && f.now == "":
		return before(RegistryFailing)
	}
	return ErrorInfo{}
}

// note has the row of each image say what is wrong with it now, or that nothing is any more.
func (k *Keeper) note(ctx context.Context, f *followed, has rows, seen sights) (changed bool, err error) {
	for _, r := range []*Row{has.current, has.previous, has.candidate} {
		if r == nil {
			continue
		}
		a, wrong := f.aim(r.Digest), k.wrongWith(f, r, seen)
		// The book may keep another text than the one that it was given, so that one is what counts.
		if wrong == r.ErrorInfo || wrong.Code == r.Code && wrong == a.noted {
			continue
		}
		if wrong.Code == "" {
			err = k.Book.ClearImageError(ctx, r.ID)
		} else {
			err = k.Book.SetImageError(ctx, r.ID, wrong)
		}
		if err != nil {
			return false, fmt.Errorf("write down what is wrong with it: %w", err)
		}
		a.noted = wrong
		return true, nil
	}
	return false, nil
}

// checkWrong says what the checks of an image found wrong with it: the first that failed for the
// machine, or why no profile works in it. What it lacks comes before what a profile spoils: a profile that
// is corrected does not mend the image. What keeps one profile out of an image that serves others is told
// of that profile.
func (f *followed) checkWrong(a *aim) ErrorInfo {
	var refused, spoilt ErrorInfo
	for _, profile := range f.profiles {
		switch one := a.as(profile).wrong; one.Code {
		case ImageUnchecked:
			return one
		case ImageRefused:
			refused = cmp.Or(refused, one)
		case ProfileInvalid:
			spoilt = cmp.Or(spoilt, one)
		}
	}
	if unfit := f.unfit(a); unfit != nil {
		return ErrorInfo{ImageRefused, unfit.Error()}
	}
	if a.runner != "" || !f.tried(a) {
		return ErrorInfo{}
	}
	return cmp.Or(refused, spoilt)
}

// publish has Of, Expected and Missing answer for what is so now.
func (k *Keeper) publish(f *followed, has rows, seen sights) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, profile := range f.profiles {
		one, why := k.chosen(f, profile, has, seen)
		delete(k.serving, profile)
		if k.missing[profile] = why; one.Digest != "" {
			k.serving[profile] = one
		}
	}
}

// chosen gives the image of a profile, or why it has none: the one in force, unless no job of the profile
// works there. The one before it serves while that one is not here or is not known to do, since it is the
// way back. One that served goes on while the engine does not say whether it is here. The lock is held.
func (k *Keeper) chosen(f *followed, profile string, has rows, seen sights) (one offered, why ErrorInfo) {
	first := true
	for _, r := range []*Row{has.current, has.previous} {
		if r == nil || seen.gone(r.Digest) {
			continue
		}
		c, passed := f.aim(r.Digest).as(profile), offered{Image{r.Reference, r.Digest, r.RunnerVersion}, true}
		switch {
		case c.passed && (seen.here(r.Digest) || k.serving[profile] == passed):
			return passed, ErrorInfo{}
		case !first:
			continue
		case c.refuses():
			return offered{}, f.refusal(f.aim(r.Digest), profile)
		case seen.here(r.Digest):
			why = c.wrong
		default:
			why = k.wrongWith(f, r, seen)
		}
		one, first = offered{Image: passed.Image}, false
	}
	if first {
		why = k.lacks(f, profile, has, seen)
	}
	return one, why
}

// lacks says why a profile has no image when none of its reference is in force and here, or nothing while
// one is on its way.
func (k *Keeper) lacks(f *followed, profile string, has rows, seen sights) ErrorInfo {
	switch {
	case has.current != nil:
		return k.wrongWith(f, has.current, seen)
	case has.candidate != nil:
		if own := f.refusal(f.aim(has.candidate.Digest), profile); own.Code != "" {
			return own
		}
		why := k.wrongWith(f, has.candidate, seen)
		if why.Code == ImageRefused || why.Code == ProfileInvalid {
			return ErrorInfo{} // Another profile was tried, or a controller before tried this one.
		}
		return why
	case has.failed != nil:
		return has.failed.ErrorInfo
	}
	return f.ask.wrong
}

// refusal says what went wrong with an image as a profile. That the image lacks something is said of the
// image once it is so as each profile, and of the profile once a job works there as another one.
func (f *followed) refusal(a *aim, profile string) ErrorInfo {
	one := a.as(profile).wrong
	switch {
	case one.Code != ImageRefused:
	case a.runner != "":
		return ErrorInfo{ProfileInvalid, "jobs of another profile work in this image. Give this one the variables and the files " +
			"that it gives them, or name another image: " + one.Message}
	case !f.each(a, (*checked).refuses):
		return ErrorInfo{}
	}
	return one
}

// blame gives what failed on this machine as the reason for which some profiles have no image,
// where no other one is known. It holds until a pass gets through to them.
func (k *Keeper) blame(err error, those ...*followed) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, f := range those {
		for _, profile := range f.profiles {
			if _, is := k.serving[profile]; !is && k.missing[profile].Code == "" {
				k.missing[profile] = ErrorInfo{ImageMissing, err.Error()}
			}
		}
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage

import (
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
	// imageRefused is of an image that did not pass its check.
	imageRefused = "image_refused"
	// ImageUnchecked is of an image of which nobody knows whether it serves: its check failed, or
	// the engine did not say whether it is here, and neither is a fault of the image.
	ImageUnchecked = "image_unchecked"
	// ProfileInvalid is of an image that nobody can check, since no profile that names it takes a job
	// on this machine. What is wrong is of the profiles, and whoever serves them says it.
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
// earlier controller said holds until somebody tried again.
func (k *Keeper) wrongWith(f *followed, r *Row, seen sights) ErrorInfo {
	a := f.aim(r.Digest)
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
	case a.check.wrong.Code != "":
		return a.check.wrong
	case r.State == Candidate:
		return before(ImageUnchecked, ProfileInvalid)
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

// publish has Of and Missing answer for what is so now. The image before the current one serves
// while that one is not here, since it is the way back. One that served goes on while the engine
// does not say whether it is here.
func (k *Keeper) publish(f *followed, has rows, seen sights) {
	k.mu.Lock()
	defer k.mu.Unlock()
	served := k.serving[f.reference].Digest
	delete(k.serving, f.reference)
	delete(k.missing, f.reference)
	for _, profile := range f.profiles {
		delete(k.refused, profile)
	}
	for _, r := range []*Row{has.current, has.previous} {
		if r == nil || !seen.here(r.Digest) && (seen.gone(r.Digest) || r.Digest != served) {
			continue
		}
		k.serving[f.reference] = Image{r.Reference, r.Digest, r.RunnerVersion}
		for profile, why := range f.aim(r.Digest).refused {
			k.refused[profile] = why
		}
		return
	}
	k.missing[f.reference] = k.lacks(f, has, seen)
}

// lacks says why a reference has no image that serves, or nothing while one is on its way.
func (k *Keeper) lacks(f *followed, has rows, seen sights) ErrorInfo {
	switch {
	case has.current != nil:
		return k.wrongWith(f, has.current, seen)
	case has.candidate != nil:
		return k.wrongWith(f, has.candidate, seen)
	case has.failed != nil:
		return has.failed.ErrorInfo
	}
	return f.ask.wrong
}

// blame gives what failed on this machine as the reason for which some references have no image,
// where no other one is known. It holds until a pass gets through to them.
func (k *Keeper) blame(err error, those ...*followed) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, f := range those {
		if _, serves := k.serving[f.reference]; !serves && k.missing[f.reference].Code == "" {
			k.missing[f.reference] = ErrorInfo{ImageMissing, err.Error()}
		}
	}
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// checks is how long the check as one profile may last, with its wait for room behind the jobs
// that are here.
const checks = 24 * time.Hour

// checked is what is known of an image as one profile since this program began: that it passed, or
// what went wrong last. The try goes on until it passed.
type checked struct {
	try
	passed bool
}

// refuses says whether no job of the profile works in the image, by the profile or by the image. The
// machine may fail the next check, which says nothing of that.
func (c *checked) refuses() bool {
	return c.wrong.Code == ImageRefused || c.wrong.Code == ProfileInvalid
}

// as gives what is known of an image as a profile.
func (a *aim) as(profile string) *checked {
	c := a.checks[profile]
	if c == nil {
		c = new(checked)
		a.checks[profile] = c
	}
	return c
}

// unknown ends the checks, and what they said counts no more. What was logged of it stays so.
func (a *aim) unknown() {
	a.runner = ""
	for _, c := range a.checks {
		c.unknown()
	}
}

func (c *checked) unknown() {
	c.leave()
	*c = checked{try: try{told: c.told}}
}

// checking says whether a check of the image goes on.
func (a *aim) checking() bool {
	for _, c := range a.checks {
		if c.work != nil {
			return true
		}
	}
	return false
}

// each says whether something is so of an image as each of its profiles.
func (f *followed) each(a *aim, is func(c *checked) bool) bool {
	return !slices.ContainsFunc(f.profiles, func(profile string) bool { return !is(a.as(profile)) })
}

// tried says whether an image was checked as each profile, also when that failed on this machine.
func (f *followed) tried(a *aim) bool {
	return f.each(a, func(c *checked) bool { return c.passed || c.wrong.Code != "" })
}

// unfit says how an image was refused, once it was as each profile: what one of them asks may be what no
// job can work with.
func (f *followed) unfit(a *aim) (why error) {
	for _, profile := range f.profiles {
		if a.as(profile).wrong.Code != ImageRefused {
			return nil
		}
		why = and(why, errors.New(a.as(profile).wrong.Message))
	}
	return why
}

// wanted is an image that is here, to be checked as one of the profiles of its reference.
type wanted struct {
	*Row
	profile string
}

// check has a runner begin in the first of these that is due. There is one at a time, since each takes the room
// of a job. One that failed comes again after a while, and those that failed less often come before it, also in
// another image, so it holds up none of them.
func (k *Keeper) check(f *followed, seen sights, all []wanted) {
	for _, a := range f.aims {
		if a.checking() {
			return
		}
	}
	as := func(one wanted) *checked { return f.aim(one.Digest).as(one.profile) }
	for _, one := range slices.SortedStableFunc(slices.Values(all), func(x, y wanted) int {
		return cmp.Compare(as(x).failures, as(y).failures)
	}) {
		c := as(one)
		if c.passed || !k.ready(&c.try) {
			continue
		}
		a, id, profile, of, image := f.aim(one.Digest), one.ID, one.profile, Image{one.Reference, one.Digest, one.RunnerVersion}, seen[one.Digest].image
		k.begin(&c.try, func(ctx context.Context) func() {
			version, err := k.checkAs(ctx, profile, of, image)
			return func() {
				if err != nil {
					k.failed(id, profile, c, err)
					return
				}
				c.well()
				c.passed, a.runner = true, version
			}
		})
		return
	}
}

// failed keeps why an image did not pass as a profile. What the profile spoils is told by whoever
// serves its scale sets, unless the image before goes on with them.
func (k *Keeper) failed(id ID, profile string, c *checked, err error) {
	switch {
	case errors.Is(err, ErrProfile):
		c.again()
		c.wrong = ErrorInfo{ProfileInvalid, err.Error()}
		if _, serves := k.Of(profile); serves {
			k.warn(id, &c.try, ProfileInvalid, err)
		}
	case errors.Is(err, ErrUnfit):
		c.rest(rests)
		k.tell(id, &c.try, ImageRefused, fmt.Errorf("as %s: %w", profile, err))
	default:
		c.again()
		c.ofMachine = true
		err = fmt.Errorf("as %s, its check failed on this machine: %w", profile, err)
		if c.refuses() {
			k.warn(id, &c.try, ImageUnchecked, err)
		} else {
			k.tell(id, &c.try, ImageUnchecked, err)
		}
	}
}

// checkAs has a limit of its own, so a check that hangs takes no time of the next one.
func (k *Keeper) checkAs(ctx context.Context, profile string, of Image, image engine.Image) (version string, err error) {
	ctx, cancel := within(ctx, checks)
	defer cancel()
	version, err = k.Check(ctx, profile, of, image)
	switch {
	case err != nil:
		return "", why(ctx, err)
	case version == "":
		return "", fmt.Errorf("%w: the runner in it does not say its version", ErrUnfit)
	case of.RunnerVersion != "" && version != of.RunnerVersion:
		return "", fmt.Errorf("%w: its runner says that it is %s, and it was %s before", ErrUnfit, version, of.RunnerVersion)
	}
	return version, nil
}

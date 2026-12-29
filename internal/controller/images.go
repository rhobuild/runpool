// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller/imagebook"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// RunnerImage is GitHub's own, in which a job runs when its profile names none. It is by its digest,
// so the jobs of a release run in what that one was tested with.
const RunnerImage = "ghcr.io/actions/actions-runner:2.339.1@sha256:c42d2486c3e48af611257202bf1616cceaa916d5b56d5a1c84a5a138d206e84f"

// smallest gives the profiles from the smallest to the largest.
func smallest(all []config.Profile) []config.Profile {
	return slices.SortedStableFunc(slices.Values(all), func(a, b config.Profile) int {
		return cmp.Or(cmp.Compare(a.Memory, b.Memory), cmp.Compare(a.CPU, b.CPU))
	})
}

// imagesOf prepares to keep the images of the profiles. A login and a check are tried from the smallest one
// on, since what works in the size of one does in that of a larger one.
func (c *controller) imagesOf(all []config.Profile) *runnerimage.Keeper {
	all = smallest(all)
	profiles := followed(all)
	type has struct{ serves, expected bool }
	passed, had := c.beats.begins(state.LoopRunner, "the images of the runners").passed, map[string]has{}
	return runnerimage.New(runnerimage.Parts{
		Profiles: profiles, Default: c.Image, Architecture: c.facts.Architecture, Engine: c.Engine, Book: imagebook.Book{Store: c.store},
		Login: c.accounts.Login, Heard: func(credential string, err error) error { return c.accounts.Heard(credential, nil, err) },
		Free: c.disks.free.Load, Check: c.newInsides(all).check, Log: c.Log,
		Passed: func(failed error) {
			passed(failed)
			changed := false
			for _, one := range profiles {
				_, serves := c.images.Of(one.Name)
				_, expected := c.images.Expected(one.Name)
				now := has{serves, expected}
				changed, had[one.Name] = changed || now != had[one.Name], now
			}
			if changed { // Its scale sets wait for that, or have to close, and the check of the machine needs one.
				c.sets.Wake()
				poke(c.imaged)
			}
		},
	})
}

// followed is what the keeper of the images knows of the profiles.
func followed(all []config.Profile) (profiles []runnerimage.Profile) {
	for _, one := range all {
		profiles = append(profiles, runnerimage.Profile{Name: one.Name, Image: one.Image, Credential: one.ImageCredential})
	}
	return profiles
}

// image is Book.Image.
func (c *controller) image(profile string) (runners.Image, bool) {
	of, is := c.images.Of(profile)
	return runners.Image(of), is
}

// find is jobParts.Image.
func (c *controller) find(ctx context.Context, of runners.Image) (engine.Image, error) {
	return c.images.Find(ctx, runnerimage.Image(of))
}

// unfit is servingParts.Unfit, by the last check of the image as the profile. Trouble of the machine or of
// a registry says nothing of the profile, and what an image lacks for all is told of the image.
func (c *controller) unfit(profile string) (known bool, why error) {
	switch missing := c.images.Missing(profile); missing.Code {
	case runnerimage.ProfileInvalid:
		return true, errors.New(missing.Message)
	case runnerimage.ImageRefused:
		return true, nil
	}
	_, serves := c.image(profile)
	return serves, nil
}

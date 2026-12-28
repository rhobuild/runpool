// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller/imagebook"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// RunnerImage is GitHub's own, in which a job runs when its profile names none. It is by its digest,
// so the jobs of a release run in what that one was tested with.
const RunnerImage = "ghcr.io/actions/actions-runner:2.339.1@sha256:c42d2486c3e48af611257202bf1616cceaa916d5b56d5a1c84a5a138d206e84f"

// trying is how long a check of an image has once there is room for it. It is more than all that a
// runner has to be ready, so what hangs says itself what it is.
const trying = finds + 4*time.Minute + protocol.TryTime

// smallest gives the profiles from the smallest to the largest.
func smallest(all []config.Profile) []config.Profile {
	return slices.SortedStableFunc(slices.Values(all), func(a, b config.Profile) int {
		return cmp.Or(cmp.Compare(a.Memory, b.Memory), cmp.Compare(a.CPU, b.CPU))
	})
}

// imagesOf prepares to keep the images of the profiles. A login and a check are tried in this order,
// and the check of the smallest one takes the least room from the jobs.
func (c *controller) imagesOf(all []config.Profile) *runnerimage.Keeper {
	all = smallest(all)
	profiles := make([]runnerimage.Profile, len(all))
	for i, one := range all {
		profiles[i] = runnerimage.Profile{Name: one.Name, Image: one.Image, Credential: one.ImageCredential}
	}
	passed, had := c.beats.begins(state.LoopRunner, "the images of the runners").passed, map[string]bool{}
	return runnerimage.New(runnerimage.Parts{
		Profiles: profiles, Default: c.Image, Architecture: c.facts.Architecture, Engine: c.Engine, Book: imagebook.Book{Store: c.store},
		Login: c.accounts.Login, Heard: func(credential string, err error) error { return c.accounts.Heard(credential, nil, err) },
		Free: c.disks.free.Load, Check: c.try, Log: c.Log,
		Passed: func(failed error) {
			passed(failed)
			changed := false
			for _, one := range profiles {
				_, has := c.images.Of(one.Name)
				changed, had[one.Name] = changed || has != had[one.Name], has
			}
			if changed { // Its scale sets wait for that, or have to close, and the check of the machine needs one.
				c.sets.Wake()
				poke(c.imaged)
			}
		},
	})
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

// try is the runnerimage.Check of this machine: a runner of the profile gets ready in the image, and
// says its version. A profile with a wrong file has nobody who could, which is no fault of the image.
func (c *controller) try(ctx context.Context, profile string, of runnerimage.Image, _ engine.Image) (version string, err error) {
	if err := c.jobs.Wrong(profile); err != nil {
		return "", fmt.Errorf("%w: %w", runnerimage.ErrProfile, err)
	}
	as, _ := c.jobs.of(profile)
	err = c.pool.Probe(ctx, runners.Trial{
		Profile: profile, Size: sizeOf(as.Profile), Image: runners.Image(of), Lasts: trying,
		Run: func(ctx context.Context, r runners.Runner) (err error) {
			version, err = c.machine.Try(ctx, r, func(err error) {
				c.Log.Warn("the check of an image has trouble", "image", of.Reference, "digest", of.Digest, "runner", r.Name, "error", err)
			})
			return err
		},
	})
	switch {
	case errors.Is(err, runners.ErrUnfit):
		err = fmt.Errorf("%w: %w", runnerimage.ErrUnfit, err)
	case errors.Is(err, runners.ErrNever):
		err = fmt.Errorf("%w: %w", runnerimage.ErrProfile, err)
	}
	return version, err
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

const (
	// trying is how long one try of an inside has once there is room for it. It is more than all that a
	// runner has to be ready, so what hangs says itself what it is.
	trying = finds + 4*time.Minute + protocol.TryTime
	// holds is how long an inside that worked is not tried again. An image that failed since comes again
	// after a day, and is to be tried then.
	holds = 24 * time.Hour
	// plain is the inside with nothing of a profile.
	plain = -1
)

// insides has the inside of a job tried: what a job finds in its capsule, by its image and by the
// variables and the files of its profile. It says whose fault it is that none works there, and what worked is
// not tried again for a while, whichever profiles and references have the same.
type insides struct {
	jobs     *jobs
	profiles []config.Profile
	least    runners.Resources // the least that any of them has of each
	never    func(size runners.Resources) (why string)
	try      func(ctx context.Context, t runners.Trial, plain bool) (runnerVersion string, err error)

	turn  chan struct{} // full while somebody tries, since what he finds may be what the next one needs
	works map[insideOf]worked
	needs map[insideOf]bool // more than the least size, as it seems: nothing worked in that
}

type insideOf struct {
	digest    string
	gives     int // the first profile that gives the same, or plain
	processes int64
}

type worked struct {
	version string
	size    runners.Resources // a job that is as large as this works too
	at      time.Time
}

func (c *controller) newInsides(all []config.Profile) *insides {
	i := &insides{jobs: c.jobs, profiles: all, turn: make(chan struct{}, 1), works: map[insideOf]worked{}, needs: map[insideOf]bool{}}
	i.least = runners.Resources{NanoCPUs: math.MaxInt64, MemoryBytes: math.MaxInt64, SwapBytes: math.MaxInt64}
	for _, p := range all {
		one := sizeOf(p)
		i.least.NanoCPUs, i.least.MemoryBytes = min(i.least.NanoCPUs, one.NanoCPUs), min(i.least.MemoryBytes, one.MemoryBytes)
		i.least.SwapBytes = min(i.least.SwapBytes, one.SwapBytes)
	}
	i.never = func(size runners.Resources) string {
		return runners.Never(size, c.pool.Whole, c.pool.Reserve, c.pool.Swap)
	}
	i.try = func(ctx context.Context, t runners.Trial, plain bool) (version string, err error) {
		t.Run = func(ctx context.Context, r runners.Runner) (err error) {
			version, err = c.machine.Try(ctx, r, plain, func(err error) {
				c.Log.Warn("the check of an image has trouble", "image", t.Image.Reference, "digest", t.Image.Digest, "runner", r.Name, "error", err)
			})
			return err
		}
		err = c.pool.Probe(ctx, t)
		return version, err
	}
	return i
}

// check is the runnerimage.Check of this machine. A profile has itself to blame when its capsule says why
// no job works there, and one works right after it with nothing of the profile. One that worked before says
// nothing of that, since the machine may have trouble only by now. The image serves the others.
func (i *insides) check(ctx context.Context, profile string, image runnerimage.Image, _ engine.Image) (version string, err error) {
	p := i.profiles[slices.IndexFunc(i.profiles, func(p config.Profile) bool { return p.Name == profile })]
	if wrong := i.jobs.Wrong(profile); wrong != nil {
		return "", spoils(profile, wrong)
	}
	if why := i.never(sizeOf(p)); why != "" {
		return "", spoils(profile, errors.New("it can never run on this machine: "+why))
	}
	select {
	case i.turn <- struct{}{}:
		defer func() { <-i.turn }()
	case <-ctx.Done():
		return "", context.Cause(ctx)
	}
	gives := i.gives(p)
	if known := i.works[insideOf{image.Digest, gives, p.PIDs}]; known.size.Fit(sizeOf(p)) > 0 && time.Since(known.at) < holds {
		return known.version, nil
	}
	if version, err = i.tried(ctx, image, p, gives); gives == plain || !errors.Is(err, capsule.ErrUnready) {
		return version, err
	}
	if _, without := i.tried(ctx, image, p, plain); without != nil {
		return "", without
	}
	return "", spoils(profile, fmt.Errorf("one works in the same image without its env and its files. Correct them, and start Runpool again. With them: %w", err))
}

// spoils keeps the words of an error alone: it may be of an image that lacks something, and this one does not.
func spoils(profile string, why error) error {
	return fmt.Errorf("the profile %s %w: %s", profile, runnerimage.ErrProfile, why.Error())
}

// gives names what a profile gives to its jobs by the first one that gives the same.
func (i *insides) gives(p config.Profile) int {
	of, _ := i.jobs.of(p.Name)
	if len(of.variables) == 0 && len(of.files) == 0 {
		return plain
	}
	return slices.IndexFunc(i.profiles, func(other config.Profile) bool {
		one, _ := i.jobs.of(other.Name)
		return one.wrong == nil && slices.EqualFunc(one.variables, of.variables, secret.Text.Equal) &&
			slices.EqualFunc(one.files, of.files, func(a, b capsule.File) bool {
				return a.Path == b.Path && a.Execute == b.Execute && a.Content.Equal(b.Content)
			})
	})
}

// tried has a job begin with what a profile gives, or with nothing of it, and gives the version of the
// runner once one works. It has the least size, since a try waits for its room and no other job begins
// meanwhile. What does not work there may need more, so the next try of it has the size of the profile, but
// only in room to spare: one mistake in a large profile would hold up the jobs of all. The turn is of
// whoever asks.
func (i *insides) tried(ctx context.Context, image runnerimage.Image, p config.Profile, gives int) (version string, err error) {
	of, size := insideOf{image.Digest, gives, p.PIDs}, sizeOf(p)
	t := runners.Trial{Profile: p.Name, Size: size, Image: runners.Image(image), Lasts: trying, Spare: true}
	if err = runners.ErrNoRoom; i.needs[of] && size != i.least {
		version, err = i.try(ctx, t, gives == plain)
	}
	if errors.Is(err, runners.ErrNoRoom) {
		t.Size, t.Spare = i.least, false
		version, err = i.try(ctx, t, gives == plain)
	}
	switch {
	case err == nil:
		i.works[of] = worked{version, t.Size, time.Now()}
	case errors.Is(err, runners.ErrUnfit): // An image that lacks something does so in any size.
		return "", fmt.Errorf("%w: %w", runnerimage.ErrUnfit, err)
	case errors.Is(err, capsule.ErrUnready) && t.Size != size:
		i.needs[of] = true
		return "", fmt.Errorf("in the least size of any profile, and next in its own if that is free then: %w", err)
	}
	return version, err
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// checks is how long the check as one profile may last, with its wait for room behind the jobs
// that are here.
const checks = 24 * time.Hour

// errNobody is of an image that no profile of its reference can try.
var errNobody = errors.New("no profile that names it takes a job here")

// verdict is what was found of an image, to be written down.
type verdict struct {
	runnerVersion string
	unfit         error                // why it serves nobody, or nil
	refused       map[string]ErrorInfo // why it does not serve some of its profiles, though it serves another
}

// check has a runner begin in an image that is here.
func (k *Keeper) check(f *followed, r *Row, image engine.Image) {
	a, id, of := f.aim(r.Digest), r.ID, Image{r.Reference, r.Digest, r.RunnerVersion}
	if a.check.work != nil || !k.ready(&a.check) {
		return
	}
	k.begin(&a.check, func(ctx context.Context) func() {
		v, err := k.examine(ctx, f.profiles, of, image)
		return func() {
			if err != nil {
				code := ImageUnchecked
				if errors.Is(err, errNobody) {
					code = ProfileInvalid
				}
				a.check.again()
				a.check.ofMachine = code == ImageUnchecked
				k.tell(id, &a.check, code, fmt.Errorf("its check failed on this machine: %w", err))
				return
			}
			a.verdict, a.refused = &v, v.refused
			for _, profile := range slices.Sorted(maps.Keys(v.refused)) {
				k.Log.Warn("an image that serves another profile does not serve this one", "profile", profile,
					"image", id.Reference, "digest", id.Digest, "code", imageRefused, "error", v.refused[profile].Message)
			}
		}
	})
}

// examine checks an image as each of its profiles in turn, until it passes as one. What one
// profile asks may be what no runner can begin with, and that is no fault of the image. It gives
// an error when nothing is known of the image.
func (k *Keeper) examine(ctx context.Context, profiles []string, of Image, image engine.Image) (verdict, error) {
	refused, idle := map[string]ErrorInfo{}, 0
	var failed error
	for _, profile := range profiles {
		version, err := k.checkAs(ctx, profile, of, image)
		if err == nil {
			return verdict{runnerVersion: version, refused: refused}, nil
		}
		if errors.Is(err, ErrUnfit) {
			refused[profile] = ErrorInfo{imageRefused, err.Error()}
		}
		if errors.Is(err, ErrProfile) {
			idle++
		}
		failed = and(failed, fmt.Errorf("as %s: %w", profile, err))
	}
	switch len(profiles) {
	case len(refused):
		return verdict{unfit: failed}, nil
	case idle:
		return verdict{}, fmt.Errorf("%w: %w", errNobody, failed)
	}
	return verdict{}, failed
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

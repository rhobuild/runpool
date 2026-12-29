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

// looks is how long the engine has to say whether it has an image.
const looks = 10 * time.Second

// look asks whether the machine has an image for its architecture. The digest of an index is
// also that of the images for the others, so one of those is not it.
func (k *Keeper) look(ctx context.Context, id ID) (engine.Image, error) {
	ctx, cancel := within(ctx, looks)
	defer cancel()
	found, err := k.Engine.Image(ctx, id.name())
	if err == nil && found.Architecture != k.Architecture {
		return engine.Image{}, fmt.Errorf("%w: %w: what the machine has as %s is for %s",
			engine.ErrNotFound, engine.ErrOtherArchitecture, id.name(), found.Architecture)
	}
	return found, why(ctx, err)
}

// sights are what the engine said in one pass of the images of a reference, by their digests.
type sights map[string]sight

// sight may also be of an image of which the engine says neither that it is here nor that it is
// gone. That one is left as it is, and holds up no other.
type sight struct {
	image engine.Image
	err   error
}

func (s sights) here(digest string) bool {
	one, seen := s[digest]
	return seen && one.err == nil
}

func (s sights) gone(digest string) bool { return errors.Is(s[digest].err, engine.ErrNotFound) }

// somebodys is of an image for another architecture, which has the name too.
func (s sights) somebodys(digest string) bool {
	return errors.Is(s[digest].err, engine.ErrOtherArchitecture)
}

// trouble is what the engine did not say, and apart what the rows say of it once a pass got as far as to
// note it there.
func (s sights) trouble(has rows) (said, unsaid error) {
	for _, digest := range slices.Sorted(maps.Keys(s)) {
		if s.here(digest) || s.gone(digest) {
			continue
		}
		err := fmt.Errorf("look for %s: %w", digest, s[digest].err)
		if slices.ContainsFunc([]*Row{has.current, has.previous, has.candidate}, func(r *Row) bool { return r != nil && r.Digest == digest }) {
			said = errors.Join(said, err)
		} else {
			unsaid = errors.Join(unsaid, err)
		}
	}
	return said, unsaid
}

// see looks for an image, once in a pass. It gives an error when no other one is to be asked
// for: the engine is away, or the pass has ended.
func (k *Keeper) see(ctx context.Context, id ID, seen sights) error {
	if _, already := seen[id.Digest]; already {
		return nil
	}
	image, err := k.look(ctx, id)
	if err != nil && (errors.Is(err, engine.ErrUnavailable) || ctx.Err() != nil) {
		return err
	}
	seen[id.Digest] = sight{image, err}
	return nil
}

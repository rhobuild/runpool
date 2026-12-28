// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// removes is how long the engine has to remove an image. Its files may be many.
const removes = 10 * time.Minute

// departure is to have the machine without one image.
type departure struct {
	try
	gone bool
}

// removing says whether the engine is removing what has a name, of whichever reference.
func (k *Keeper) removing(name string) bool {
	for id, d := range k.leaving {
		if d.work != nil && id.name() == name {
			return true
		}
	}
	return false
}

// leave retires what no profile names any more, and takes away each image that is retiring once
// nothing needs it. One that the machine had before, or that somebody gave a name since, stays.
func (k *Keeper) leave(ctx context.Context, all []Row) error {
	var failed []error
	retired, waiting := map[string]bool{}, map[ID]bool{}
	for _, r := range all {
		named := slices.ContainsFunc(k.followed, func(f *followed) bool { return f.reference == r.Reference })
		switch {
		case r.State == Retiring:
			waiting[r.ID] = true
			failed = append(failed, k.removal(ctx, r, all))
		case !named && !retired[r.Reference]:
			retired[r.Reference] = true
			if err := k.Book.RetireImages(ctx, r.Reference); err != nil {
				failed = append(failed, fmt.Errorf("retire the images of %s: %w", r.Reference, err))
			}
		}
	}
	for id := range k.leaving {
		if !waiting[id] {
			delete(k.leaving, id)
		}
	}
	return errors.Join(failed...)
}

// removal takes the next step to have the machine without an image that is retiring.
func (k *Keeper) removal(ctx context.Context, r Row, all []Row) error {
	d := k.leaving[r.ID]
	if d == nil {
		// The engine may go on with a pull that was left, so its image may still come.
		d = &departure{try: try{at: time.Now().Add(each)}}
		k.leaving[r.ID] = d
	}
	if d.work != nil || !k.due(d.at) {
		return nil
	}
	serves := false // the same image by the same name, of another reference
	for _, other := range all {
		if other.Digest == r.Digest && other.InUse {
			return nil // no container of that runner may be there yet, and then the engine removes it
		}
		serves = serves || other.State != Retiring && other.ID.name() == r.ID.name()
	}
	if !d.gone && !r.Preexisting && !serves {
		k.remove(r, d)
		return nil
	}
	if err := k.Book.ForgetImage(ctx, r.ID); err != nil {
		return fmt.Errorf("forget the image %s of %s: %w", r.Digest, r.Reference, err)
	}
	return nil
}

// remove takes an image away by the name that Runpool pulled it by. When one served here and its name
// has one for another architecture by now, that one is somebody's.
func (k *Keeper) remove(r Row, d *departure) {
	id := r.ID
	k.begin(&d.try, func(ctx context.Context) func() {
		ctx, cancel := within(ctx, removes)
		defer cancel()
		found, err := k.Engine.Image(ctx, id.name())
		if err == nil && len(found.Names) == 0 && (r.RunnerVersion == "" || found.Architecture == k.Architecture) {
			err = why(ctx, k.Engine.RemoveImage(ctx, id.name()))
		}
		return func() {
			if err == nil || errors.Is(err, engine.ErrNotFound) {
				d.gone = true
				return
			}
			d.again()
			if d.told.news(err) {
				k.Log.Warn("an image that no profile needs stays on the machine", "image", id.Reference, "digest", id.Digest, "error", err)
			}
		}
	})
}

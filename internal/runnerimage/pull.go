// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package runnerimage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

const (
	// answers is how long a registry has to say which digest a tag has.
	answers = time.Minute
	// pulls is how long one image may take to be here. It ends a pull that hangs, and one that is
	// cut begins again with little of what had come, so it is far above what a slow line needs.
	pulls = 2 * time.Hour
	// pauses is how long a registry is left alone when it was asked too often. The engine does
	// not say for how long it wants to be.
	pauses = time.Hour
)

// pause is of a registry that was asked too often. It counts what the machine asks, whatever the
// image is.
type pause struct {
	until time.Time
	why   error
}

// reaches says whether a registry may be asked now for what a try wants of it.
func (k *Keeper) reaches(f *followed, id ID, t *try, code string) bool {
	if !k.ready(t) {
		return false
	}
	p := k.paused[f.registry]
	if k.due(p.until) {
		return true
	}
	k.tell(id, t, code, p.why)
	return false
}

// putOff has a registry asked again later.
func (k *Keeper) putOff(f *followed, id ID, t *try, code string, err error, ofMachine bool) {
	if errors.Is(err, engine.ErrLimited) {
		k.paused[f.registry] = pause{time.Now().Add(pauses), err}
	}
	t.again()
	t.ofMachine, t.byEngine = ofMachine, true
	k.tell(id, t, code, err)
}

// ofMachine says whether a question that the engine took to a registry failed by the engine: it went
// away, or it does not even say what the machine has. All else is taken for a fault of the registry.
func (k *Keeper) ofMachine(ctx context.Context, f *followed, err error) bool {
	if err == nil || errors.Is(err, engine.ErrUnavailable) {
		return err != nil
	}
	ctx, cancel := within(ctx, looks)
	defer cancel()
	_, err = k.Engine.Image(ctx, f.reference)
	return err != nil && !errors.Is(err, engine.ErrNotFound)
}

// askDigest asks the registry of a tag which digest it has now.
func (k *Keeper) askDigest(f *followed) {
	k.begin(&f.ask, func(ctx context.Context) func() {
		asked, cancel := within(ctx, answers)
		defer cancel()
		var digest string
		err := k.by(asked, f, func(login *engine.Login) (err error) {
			if digest, err = k.Engine.Digest(asked, f.reference, login); err == nil && !engine.Pinned(digest) {
				err = fmt.Errorf("it says that the digest is %q", digest)
			}
			return err
		})
		ofMachine := k.ofMachine(ctx, f, err)
		return func() {
			if err != nil {
				k.putOff(f, f.id(f.now), &f.ask, k.unanswered(f), err, ofMachine)
				return
			}
			f.ask.well()
			f.now, f.ask.at = digest, time.Now().Add(asks)
		}
	})
}

// unanswered is the code of what a registry did not say or give.
func (k *Keeper) unanswered(f *followed) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, profile := range f.profiles {
		if _, is := k.serving[profile]; is {
			return RegistryFailing
		}
	}
	return ImageMissing
}

// pull brings an image that the machine does not have.
func (k *Keeper) pull(f *followed, r *Row) {
	a, id := f.aim(r.Digest), r.ID
	if a.pull.work != nil {
		return
	}
	if k.free == 0 {
		k.warn(id, &a.pull, DiskLow, errLow)
		return
	}
	if a.pull.wrong.Code == DiskLow && k.free >= a.room+a.room/10 { // It may fit now.
		a.pull.at = time.Time{}
	}
	if !k.reaches(f, id, &a.pull, k.unanswered(f)) {
		return
	}
	free := k.free
	if a.pull.failures == 0 {
		k.Log.Info("an image is being pulled", "image", id.Reference, "digest", id.Digest)
	}
	k.begin(&a.pull, func(ctx context.Context) func() {
		pulled, cancel := within(ctx, pulls)
		defer cancel()
		err := k.obtain(pulled, f, id)
		ofMachine := k.ofMachine(ctx, f, err)
		return func() {
			switch {
			case err == nil:
				a.had()
			case errors.Is(err, ErrUnfit):
				a.pull.again()
				a.unfit = err
			case errors.Is(err, errLow):
				k.tell(id, &a.pull, DiskLow, a.cut(free))
			default:
				k.putOff(f, id, &a.pull, k.unanswered(f), err, ofMachine)
			}
		}
	})
}

// had ends what was wrong with having an image here, whoever brought it.
func (a *aim) had() {
	a.pull.well()
	a.cuts, a.room = 0, 0
}

// cut has a pull that a low disk ended wait for longer each time, up to a day. It takes the same
// room again, and the disk may get low by that alone. After the first one nobody knows that yet, so
// the next comes once the disk has room. Those after it do once there is a tenth more than any had.
func (a *aim) cut(free int64) error {
	long := min(time.Hour<<min(a.cuts, 5), rests)
	a.pull.rest(long)
	a.pull.ofMachine = a.cuts == 0
	a.cuts, a.room = a.cuts+1, max(a.room, free)
	return fmt.Errorf("the disk of the images got low while it was pulled, so the next pull comes after %s, or once there is more room", long)
}

// endPulls ends each pull that goes on, since each one takes more of a disk that is low.
func (k *Keeper) endPulls() {
	for _, f := range k.followed {
		for _, a := range f.aims {
			if a.pull.work != nil {
				a.pull.work.stop(errLow)
			}
		}
	}
}

// obtain gives no error when the machine has the image, whatever the engine said of the pull.
// ErrUnfit is of one that is for another architecture, which the same digest always will be.
func (k *Keeper) obtain(ctx context.Context, f *followed, id ID) error {
	err := k.by(ctx, f, func(login *engine.Login) error {
		_, err := engine.Obtain(ctx, k.Engine, id.name(), k.Architecture, login)
		return err
	})
	if ctx.Err() != nil {
		return err
	}
	_, missing := k.look(ctx, id)
	if missing == nil || !errors.Is(missing, engine.ErrNotFound) {
		return missing
	}
	switch {
	case err == nil:
		return fmt.Errorf("its pull ended well, and it is not here: %w", missing)
	case errors.Is(err, engine.ErrOtherArchitecture):
		return fmt.Errorf("%w: %w", ErrUnfit, err)
	}
	return err
}

// by asks a registry with the credential of each profile in turn, until one serves. Each login
// is of that registry alone.
func (k *Keeper) by(ctx context.Context, f *followed, ask func(login *engine.Login) error) error {
	var failed error
	for _, credential := range f.credentials {
		var login *engine.Login
		var err error
		if credential != "" {
			login, err = k.Login(ctx, credential, f.registry)
		}
		if err == nil {
			err = ask(login)
			if credential != "" {
				err = k.Heard(credential, err)
			}
		}
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			failed = why(ctx, err)
			break
		}
		failed = and(failed, err)
	}
	return fmt.Errorf("the registry %s did not give %s: %w", f.registry, f.reference, failed)
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package uninstall

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// Remover takes away what one instance has, once its Check found nothing that keeps it. Each thing goes
// first and what the state says of it after, so whatever is still there is written down: the same command
// goes on from wherever this one failed or was killed. A damaged state takes no change, and what is left is
// found by the engine alone.
type Remover struct {
	Check
	Store  *state.Store
	Engine engine.Engine // with a limit for each question, and for each thing that it ends or removes
	Facts  engine.Facts  // what the engine says of itself
	Taken  time.Time     // when the place of the controller was, which may have left the engine a pull
	// Stop ends a runner, which tells GitHub what became of its job.
	Stop func(ctx context.Context, runner string) error
	// GitHub gives who asks about the runners of a set, with the pause of its credential, and Delete deletes a
	// set there. Both are for the sets that Find found.
	GitHub func(of scalesets.Row) (runners.GitHub, *runners.Hold)
	Delete func(ctx context.Context, f scalesets.Found) error
	// Sweep removes what a check of the machine left that was killed.
	Sweep func(ctx context.Context) error
	Out   io.Writer // for a person
}

// Remove leaves nothing of an inventory but what is known to stay, and last the state goes. What fails is
// named and keeps no other thing. An engine or a state that does not answer ends it, and so does a job that
// began since the check.
func (r Remover) Remove(ctx context.Context, i Inventory, k Known) error {
	one := &removal{Remover: r, Inventory: i, sets: k.Sets, absent: map[int64]bool{}}
	for _, step := range []func(context.Context) error{one.end, one.free, one.clean, one.retire, one.forget} {
		if err := step(ctx); err != nil {
			return errors.Join(append(one.stays, err)...)
		}
	}
	if len(one.stays) > 0 {
		return errors.Join(one.stays...)
	}
	left, err := one.left(ctx)
	if err != nil {
		return err
	}
	if err := more(left); err != nil {
		return err
	}
	return r.Store.Remove(ctx)
}

// removal is one that goes on.
type removal struct {
	Remover
	Inventory
	sets   []scalesets.Found
	absent map[int64]bool // the runners of which GitHub says that it has none, by their rows
	stays  []error        // what failed, and is still there
}

// end stops every runner when its job may end. One that has none ends too, and gets no job meanwhile.
func (r *removal) end(ctx context.Context) error {
	if !r.StopJobs {
		return nil
	}
	var mu sync.Mutex
	var failed error
	running(r.Objects, func(capsule engine.Object) {
		if err := r.Stop(ctx, capsule.Owner.Runner); err != nil {
			mu.Lock()
			defer mu.Unlock()
			failed = errors.Join(failed, fmt.Errorf("stop the runner %s: %w", capsule.Owner.Runner, err))
		}
	})
	if errors.Is(failed, engine.ErrUnavailable) || ctx.Err() != nil {
		return errors.Join(failed, ctx.Err())
	}
	r.stay(failed)
	return nil
}

// clean removes all that has the labels of the instance, whatever the state says of it, and what a check of
// the machine left that was killed. Then the state hears of each runner and cache volume of which the engine
// has nothing more.
func (r *removal) clean(ctx context.Context) error {
	its := engine.Made(r.Objects)
	var failed error
	if !r.StopJobs {
		var jobs []Job
		jobs, failed = r.hear(ctx, its)
		if err := errors.Join(ctx.Err(), r.lets(jobs)); err != nil || errors.Is(failed, engine.ErrUnavailable) {
			return errors.Join(failed, err)
		}
		its = slices.DeleteFunc(its, runs)
	}
	failed = errors.Join(failed, engine.RemoveAll(ctx, r.Engine, its))
	left, err := r.left(ctx)
	if err != nil {
		return errors.Join(failed, err)
	}
	if failed == nil { // A runner of which something is left stays in the state, and its set at GitHub.
		failed = more(left)
	}
	r.stay(failed)
	r.stay(r.Sweep(ctx))
	return r.write(ctx, "what the machine has no more", func(tx *state.Tx) error { return r.gone(tx, left) })
}

// hear removes every capsule that runs, each one as soon as it was heard once more: a job ends only by the
// word for it, and one may have begun since the check. GitHub has let go of a runner in the middle of its
// job, and it still gives one to each runner of the sets that stay, since nobody asked it to let them go.
func (r *removal) hear(ctx context.Context, its []engine.Object) (jobs []Job, failed error) {
	if r.Find == nil && slices.ContainsFunc(its, runs) {
		fmt.Fprintln(r.Out, "GitHub is not told, and may give a job to a runner until its container goes. One that begins just then ends with it.")
	}
	var mu sync.Mutex
	jobs = r.jobs(ctx, its, runners.Listens, func(capsule engine.Object) {
		err := engine.RemoveAll(ctx, r.Engine, []engine.Object{capsule})
		mu.Lock()
		defer mu.Unlock()
		failed = errors.Join(failed, err)
	})
	return jobs, failed
}

// gone writes down each runner and cache volume of which nothing is left on the machine.
func (r *removal) gone(tx *state.Tx, left []engine.Object) error {
	there := map[int64]bool{}
	for _, one := range r.Runners {
		if slices.ContainsFunc(left, func(o engine.Object) bool { return o.Owner.Runner == one.Name }) {
			there[one.ID] = true
			continue
		}
		var err error
		if one.RemovedAt.IsZero() {
			err = errors.Join(tx.MarkRunnerFinished(one.ID, state.End{}), tx.MarkRunnerRemoved(one.ID))
		}
		if err == nil && r.absent[one.ID] {
			err = tx.RecordRunnerAbsent(one.ID)
		}
		if err != nil {
			return err
		}
	}
	for _, v := range r.Volumes {
		if there[v.RunnerID] || slices.ContainsFunc(left, func(o engine.Object) bool { return o.Kind == engine.KindVolume && o.Name == v.Name }) {
			continue
		}
		if err := errors.Join(tx.RetireVolume(v.Name), tx.ForgetVolume(v.Name)); err != nil {
			return err
		}
	}
	return nil
}

// forget removes the images that Runpool pulled. One that something else on the machine needs by now stays,
// which fails nothing. So do all of them when another engine pulled them, as with a state that was restored on
// another machine: nobody knows who brought those that this one has.
func (r *removal) forget(ctx context.Context) error {
	if len(r.Images) > 0 && (r.PulledBy.ID != r.Facts.ID || r.PulledBy.Architecture != r.Facts.Architecture) {
		fmt.Fprintln(r.Out, "Not removed: the images above, since the state does not say that this container engine pulled them.")
		return nil
	}
	for _, one := range r.Images {
		row := runnerimage.Row{ID: runnerimage.ID{Reference: one.Reference, Digest: one.Digest}, RunnerVersion: one.RunnerVersion, Preexisting: one.Preexisting}
		err := runnerimage.Remove(ctx, r.Engine, r.Facts.Architecture, row)
		if errors.Is(err, engine.ErrNotFound) {
			select { // It has no label, so one that came after its row went would be of nobody.
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Until(r.Taken.Add(runnerimage.Comes))):
			}
			err = runnerimage.Remove(ctx, r.Engine, r.Facts.Architecture, row)
		}
		if err != nil && !errors.Is(err, engine.ErrNotFound) {
			switch err = fmt.Errorf("the image %s stays on this machine: %w", one.Reference, err); {
			case errors.Is(err, engine.ErrInUse):
				fmt.Fprintln(r.Out, "Not removed:", err)
			case errors.Is(err, engine.ErrUnavailable), ctx.Err() != nil: // as the next ones would
				return err
			default:
				r.stay(err)
			}
			continue
		}
		if err := r.write(ctx, "that the machine has no image "+one.Reference, func(tx *state.Tx) error {
			return errors.Join(tx.RetireImages(one.Reference), tx.ForgetImage(one.Reference, one.Digest))
		}); err != nil && !(errors.Is(err, state.ErrWrongState) && len(r.stays) > 0) { // A runner that stays may have it in its row.
			return err
		}
	}
	return nil
}

// stay names what failed, if something did, and what is still there with it.
func (r *removal) stay(why error) {
	if why != nil {
		r.stays = append(r.stays, why)
	}
}

// more is of what is there after all that was listed went. A controller that was killed may have asked for it.
func more(left []engine.Object) error {
	if len(left) == 0 {
		return nil
	}
	return fmt.Errorf("the container engine has made more of this instance since: the %s %s", left[0].Kind, left[0].Name)
}

// left is what the engine still has of the instance.
func (r *removal) left(ctx context.Context) ([]engine.Object, error) {
	all, err := r.Engine.Owned(ctx, engine.Owner{Instance: r.Instance})
	if err != nil {
		return nil, fmt.Errorf("ask the container engine what it still has of this instance: %w", err)
	}
	return engine.Made(all), nil
}

// write has the state say what became so.
func (r *removal) write(ctx context.Context, what string, change func(*state.Tx) error) error {
	if r.Damaged() {
		return nil
	}
	if err := r.Store.Update(ctx, change); err != nil {
		return fmt.Errorf("write down %s: %w", what, err)
	}
	return nil
}

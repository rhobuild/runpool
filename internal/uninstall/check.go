// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package uninstall

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// Check finds what keeps an instance from being removed, before anything of it goes. Whoever asks has
// taken the place of its controller, so nothing new begins meanwhile.
type Check struct {
	// Find looks for a scale set at GitHub, or is nil when the sets stay there.
	Find func(ctx context.Context, r scalesets.Row) (scalesets.Found, error)
	// Busy says whether the runner of a capsule that runs has a job, which it has not when it says nothing
	// of one for a while. With an error nobody knows.
	Busy     func(ctx context.Context, id string, silence time.Duration) (bool, error)
	StopJobs bool // a job that runs may be ended
}

// Known is what the check found, beside the inventory.
type Known struct {
	Sets []scalesets.Found // none when they stay at GitHub
	Jobs []Job
}

// Job is of a runner that has one, or that may have one.
type Job struct {
	Runner string
	Unsure error // why nobody knows whether it has one, or nil
}

func (j Job) String() string {
	if j.Unsure != nil {
		return fmt.Sprintf("%s may have a job: %v", j.Runner, j.Unsure)
	}
	return j.Runner + " has a job"
}

// Know gives what is known of an instance that nothing keeps, or else all that one step has against it.
// The jobs are the last step, since a runner that waits may get one at any moment.
func (c Check) Know(ctx context.Context, i Inventory) (k Known, err error) {
	if err := c.whole(i); err != nil {
		return k, err
	}
	if k.Sets, err = c.sets(ctx, i.Sets); err != nil {
		return k, err
	}
	k.Jobs = c.jobs(ctx, i.Objects, capsule.Silence, func(engine.Object) {})
	return k, c.lets(k.Jobs)
}

// lets refuses the jobs that nobody said may end.
func (c Check) lets(jobs []Job) error {
	if c.StopJobs {
		return nil
	}
	var running []error
	for _, j := range jobs {
		running = append(running, errors.New(j.String()))
	}
	return refused("wait until no runner has a job, or end them with --stop-jobs", running)
}

// refused has in one error all that keeps an instance, and what to do. It gives none when nothing does.
func refused(why string, all []error) error {
	if len(all) == 0 {
		return nil
	}
	return fmt.Errorf("%s:\n%w", why, errors.Join(all...))
}

// whole refuses an instance of which something was not read. A damaged state is no reason while the
// scale sets stay: each container, network and volume that it has lost is still found by its labels.
// Nothing finds a scale set or an image that it has lost, and Write says so.
func (c Check) whole(i Inventory) error {
	why, unread := "not all that this instance has was read", i.Unread
	switch {
	case !i.Damaged():
	case c.Find == nil:
		unread = slices.DeleteFunc(slices.Clone(unread), func(err error) bool { return errors.Is(err, state.ErrDamaged) })
	default:
		why += ". The state may have lost a scale set, and --scale-sets keep goes on without it"
	}
	return refused(why, unread)
}

// sets looks for each scale set, and has every one that nobody could ask about in its error.
func (c Check) sets(ctx context.Context, rows []scalesets.Row) (all []scalesets.Found, err error) {
	if c.Find == nil {
		return nil, nil
	}
	var unknown []error
	for _, r := range rows {
		found, err := c.Find(ctx, r)
		if err != nil {
			unknown = append(unknown, fmt.Errorf("%s of %s: %w", r.Name, r.Target.URL, err))
		}
		all = append(all, found)
	}
	return all, refused("GitHub did not say of each scale set whether it has it. Correct what follows, or leave them all there with --scale-sets keep", unknown)
}

// jobs asks every capsule that runs whether its runner has one, and does something with each that has none
// as soon as that is known.
func (c Check) jobs(ctx context.Context, all []engine.Object, silence time.Duration, idle func(capsule engine.Object)) (jobs []Job) {
	var mu sync.Mutex
	running(all, func(one engine.Object) {
		busy, err := c.Busy(ctx, one.ID, silence)
		if !busy && err == nil {
			idle(one)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		jobs = append(jobs, Job{Runner: one.Owner.Runner, Unsure: err})
	})
	slices.SortFunc(jobs, func(a, b Job) int { return cmp.Compare(a.Runner, b.Runner) })
	return jobs
}

// running does something with every capsule that ran, at once: each one may take as long as all of them.
func running(all []engine.Object, do func(capsule engine.Object)) {
	var each sync.WaitGroup
	for _, one := range all {
		if runs(one) {
			each.Go(func() { do(one) })
		}
	}
	each.Wait()
}

func runs(one engine.Object) bool { return one.Owner.Part == engine.PartCapsule && one.State.Running }

// Write shows what of an instance does not go as a person may expect by its inventory.
func (k Known) Write(to io.Writer) {
	others := slices.DeleteFunc(slices.Clone(k.Sets), func(f scalesets.Found) bool { return f.Other == nil })
	section(to, "Scale sets that stay at GitHub, since they are not the ones that this instance made", others, func(f scalesets.Found) string {
		return fmt.Sprintf("%s of %s: %v", f.Name, f.Target.URL, f.Other)
	})
	section(to, "Runners whose job ends with them", k.Jobs, Job.String)
}

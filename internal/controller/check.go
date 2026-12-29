// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/isolation"
	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/runners"
)

// checker is the instance of a check that no controller makes. None has it for its own, since those are
// of eight hexadecimal digits.
const checker = "doctor"

// ErrChecked is of a second one of those checks: each would remove what the other tries with.
var ErrChecked = errors.New("another `runpool doctor` checks this machine now: wait until it ends")

// Checker has the place of a check that no controller makes, until that is left. One that was killed left
// its containers and its networks, so what is of that place is removed first, and again as it is left, also
// after ctx has ended. When the check was cut, what the engine was making then may come after its answer, so
// that is looked for once more.
func (p Parts) Checker(ctx context.Context) (leave func(cut bool) error, err error) {
	place, err := p.checker(ctx)
	if err != nil {
		return nil, err
	}
	return place.leave, nil
}

func (p Parts) checker(ctx context.Context) (place clearing, err error) {
	place.engine = p.Engine
	place.after = context.WithoutCancel(ctx) //nolint:forbidigo // what is left has to go also after a stop, and has its own end
	place.name, err = p.Take(ctx, checker)
	if errors.Is(err, ErrNotAlone) {
		return place, ErrChecked
	}
	if err != nil {
		return place, err
	}
	if err := place.clear(ctx); err != nil {
		return place, errors.Join(err, place.name.Close())
	}
	return place, nil
}

// clearing is that place while somebody has it.
type clearing struct {
	name   io.Closer
	engine Engine
	after  context.Context
}

// leave lets go of the name last, since whoever has it next takes all that is there for his.
func (c clearing) leave(cut bool) error {
	left := c.clear(c.after)
	if cut {
		<-time.After(again)
		left = c.clear(c.after)
	}
	return errors.Join(left, c.name.Close())
}

func (c clearing) clear(ctx context.Context) error {
	ctx, enough := context.WithTimeoutCause(ctx, answers, fmt.Errorf("the engine did not end in %s", answers))
	defer enough()
	all, err := c.engine.Owned(ctx, engine.Owner{Instance: checker})
	if err = errors.Join(err, engine.RemoveAll(ctx, c.engine, engine.Made(all))); err != nil {
		return fmt.Errorf("remove what a check of this machine left on it: %w", err)
	}
	return nil
}

// Sweep removes what a `runpool doctor` left that was killed. While one goes on it gives ErrChecked.
func (p Parts) Sweep(ctx context.Context) error {
	place, err := p.checker(ctx)
	if err != nil {
		return err
	}
	return place.name.Close()
}

// clears sweeps, or what is there would stay on a machine where nobody calls another doctor. One that goes on
// has the name, and may be killed yet, so this waits until it had the name itself. None that has the state of
// this controller begins a check after that: it asks first whether this one runs.
func (c *controller) clears(ctx context.Context) {
	for failed := new(trouble); ; {
		err := c.Sweep(ctx)
		if err == nil || ctx.Err() != nil {
			return
		}
		if !errors.Is(err, ErrChecked) {
			failed.say(c.Log, "what a `runpool doctor` that was killed may have left was not removed, and that is tried again", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

// Never says why no job of a profile can ever begin on the machine of an engine, or nothing.
func (p Parts) Never(e engine.Facts, of config.Profile) string {
	whole, noSwap := p.whole(e)
	return runners.Never(sizeOf(of), whole, reserved(p.File), noSwap)
}

// LowDisks says of each disk that is under its floor what the first look of a controller would, with an
// error for each that was not measured.
func (p Parts) LowDisks(ctx context.Context) (low []string, err error) {
	ctx, over := context.WithTimeout(ctx, hangs)
	defer over()
	spaces, err := p.Disks(ctx)
	disks := newDisks(p.Folder, p.File.Reserve.FreeDisk, nil, nil, p.Log)
	for _, one := range spaces {
		low = append(low, disks.short(one)...)
	}
	return low, err
}

// CheckOnce checks the machine as the next controller would at its start, for whoever has the place of Checker,
// and says in the stead of which job. It takes the room of the least one, and asks nobody for it. Images are
// those of the state. It pulls none, and says when that of the job is not here.
func (p Parts) CheckOnce(ctx context.Context, e engine.Facts, self engine.Self, images []runnerimage.Row) (stead string, v isolation.Verdict, err error) {
	ctx, enough := context.WithTimeoutCause(ctx, checking, fmt.Errorf("the check did not end in %s", checking))
	defer enough()
	networks := sourceOf(p.Engine, checker, p.File.Network, p.File.Profiles)
	networks.machine = p.Networks
	found := networks.read(ctx)
	if found.err != nil {
		return "", v, fmt.Errorf("the networks of the machine are not known: %w", found.err)
	}
	with := newJobs(jobParts{Instance: checker, Isolation: p.File.Isolation, Profiles: p.File.Profiles, Files: p.Files})
	as, unread, err := p.stead(ctx, e, images, chooser{
		File: p.File, jobs: with, never: func(of config.Profile) string { return p.Never(e, of) },
		rules: func(profile string) (rules, error) { return found.of(profile), nil },
	})
	if err != nil {
		return "", v, err
	}
	if v, err = p.Check(ctx, p.maker(e, self), as.asks(with, "check", found.of(as.profile))); err != nil {
		err = fmt.Errorf("%w%s", as.wrong(err), unread)
	}
	return as.String() + unread, v, err
}

// stead chooses as a controller that has just begun: of the profiles with an image in force and, while none has
// one, by the image that each names, as the machine has it. That one may be older than what its registry gives
// to the controller, or not here, which unread says.
func (p Parts) stead(ctx context.Context, e engine.Facts, images []runnerimage.Row, by chooser) (as place, unread string, err error) {
	keeper := runnerimage.New(runnerimage.Parts{Profiles: followed(p.File.Profiles), Default: p.Image, Architecture: e.Architecture, Engine: p.Engine, Log: p.Log})
	if err := keeper.Recall(ctx, images); err != nil {
		return as, "", fmt.Errorf("the images of the jobs are not known: %w", err)
	}
	by.image = func(profile string) (runners.Image, bool) {
		of, is := keeper.Expected(profile)
		return runners.Image(of), is
	}
	by.find = func(ctx context.Context, of runners.Image) (engine.Image, error) {
		return keeper.Find(ctx, runnerimage.Image(of))
	}
	if as, err = by.reaches(ctx); err != nil || as.profile != "" {
		return as, "", err
	}
	absent := map[string]bool{}
	by.image = func(profile string) (runners.Image, bool) {
		of, _ := by.jobs.of(profile)
		return runners.Image{Reference: cmp.Or(of.Image, p.Image)}, true
	}
	by.find = func(ctx context.Context, of runners.Image) (engine.Image, error) {
		made, err := p.Engine.Image(ctx, of.Reference)
		if absent[of.Reference] = errors.Is(err, engine.ErrNotFound); absent[of.Reference] {
			return engine.Image{}, nil
		}
		return made, err
	}
	as, err = by.reaches(ctx)
	switch {
	case err == nil && as.profile == "":
		err = errors.New("no job of any profile could begin on this machine")
	case absent[as.image.Reference]:
		unread = " (its image is not on this machine yet, so a proxy that it may name is not known)"
	}
	return as, unread, err
}

// Whole gives what Attention tells of a controller that runs and of no part of its work: its signs of life,
// and why its machine takes no jobs. Checked says whether the last check of the machine is surely its own:
// that of the controller before stays in the state until this one has made it. While it is not, why is what
// the state says of that, or nothing.
func (s Seen) Whole() (needs []Attention, checked bool, why string) {
	j := s.judge(true)
	j.controller()
	switch code := j.closedFor(); {
	case j.tells(storeFailing): // What the state says is of before.
	case code == "": // It takes jobs, and takes none before that.
		checked = true
	case code == isolationUnchecked, code == starting && s.Host.Admission.Code == starting:
		why = s.Host.Admission.Message
	case code != starting:
		checked = !s.Host.IsolationCheckedAt.Before(s.Host.ControllerHeardSince)
	}
	return j.told(), checked, why
}

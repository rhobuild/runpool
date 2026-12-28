// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/egress"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/internal/state"
)

const (
	// finds is how long the store and the engine have for what a capsule is made of. A start that gets
	// no answer ends then, and its place is free once the engine says that nothing of its runner is left.
	finds = time.Minute
	// logs is how much the engine keeps of what a capsule and its gateway say. That a runner has a job
	// is said each minute, and in the days of the longest one it all fits.
	logs = 8 << 20
)

// jobParts is what the capsules of one machine are made with.
type jobParts struct {
	Store  *state.Store
	Engine interface {
		MakeVolume(ctx context.Context, name string, o engine.Owner) error
	}
	Instance string

	// These are of the configuration. Files has one for each of Profiles, in their order, as
	// config.File.ReadFiles gives them.
	Isolation config.Isolation
	Profiles  []config.Profile
	Files     []config.Files

	// Image gives the image of a row as the machine has it. It pulls none.
	Image func(ctx context.Context, of runners.Image) (engine.Image, error)
	// Reach gives the uplink of a runner and what its job may reach. It is asked once for each, when
	// nothing but its capsule is still to be made.
	Reach func(r runners.Runner) (engine.Network, egress.Reach, error)
}

// jobs says what the capsule of each runner is made for. The row of a runner has its image, and the
// size by which its place was counted. Its profile says the rest, as this controller has read it: a
// runner that an earlier one left without its capsule gets none, and is taken away.
type jobs struct {
	jobParts
	profiles map[string]profiled // by their names in the form of labels.Fold

	mu     sync.Mutex
	cached map[int64]bool // the scale sets whose jobs get a cache volume, by their rows
}

// profiled is what a profile gives to each of its jobs.
type profiled struct {
	config.Profile
	variables []secret.Text
	files     []capsule.File
	wrong     error // with its files, or nil
}

// inside is what a profile gives, from it and its own files alone.
func inside(p config.Profile, files config.Files) profiled {
	of := profiled{Profile: p}
	if files.Err != nil {
		of.wrong = fmt.Errorf("the files of the profile %s: %w", p.Name, files.Err)
	}
	for _, v := range p.Env {
		of.variables = append(of.variables, secret.Hide(v.Name+"="+v.Value))
	}
	for _, f := range files.Contents {
		of.files = append(of.files, capsule.File{Path: f.Path, Content: f.Data, Execute: f.Execute})
	}
	return of
}

func newJobs(p jobParts) *jobs {
	j := &jobs{jobParts: p, profiles: map[string]profiled{}, cached: map[int64]bool{}}
	for i, one := range p.Profiles {
		j.profiles[labels.Fold(one.Name)] = inside(one, p.Files[i])
	}
	return j
}

// of gives a profile by its name in any capitals: a row may have others than the configuration.
func (j *jobs) of(profile string) (one profiled, configured bool) {
	one, configured = j.profiles[labels.Fold(profile)]
	return one, configured
}

// parent is where all the jobs of a machine are counted together, so they share its processors with its
// own programs as one of them, and not each job as one.
func (j *jobs) parent() string { return "runpool" + j.Instance }

// Wrong says what is wrong with the files of a profile, or nothing. No job of it would begin, so
// whoever serves its scale sets keeps them closed and says why. The other profiles serve.
func (j *jobs) Wrong(profile string) error {
	of, _ := j.of(profile)
	return of.wrong
}

// Cache says whether the jobs of a scale set get a cache volume from now on. It comes before the set
// is served, or its first job would have none.
func (j *jobs) Cache(scaleSetID int64, volume bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.cached[scaleSetID] = volume
}

// For is Machine.Job. What can fail with nothing done comes first, and what the job reaches last: its
// gateway is kept up to date from then on. No error of it is of the image.
func (j *jobs) For(ctx context.Context, r runners.Runner) (job capsule.Job, err error) {
	ctx, enough := context.WithTimeoutCause(ctx, finds, fmt.Errorf("the machine had %s for it", finds))
	defer enough()
	of, configured := j.of(r.Profile)
	if !configured {
		return job, fmt.Errorf("the profile %s is not in the configuration", r.Profile)
	}
	if of.wrong != nil {
		return job, of.wrong
	}
	job = capsule.Job{
		Wall: engine.Wall(j.Isolation),
		Limits: engine.Limits{
			Processors: r.Size.NanoCPUs, Memory: r.Size.MemoryBytes, Swap: r.Size.SwapBytes, Processes: of.PIDs, Log: logs, Stop: runners.Ends,
			Parent: j.parent(),
		},
		Variables: of.variables, Files: of.files,
	}
	if job.Image, err = j.Image(ctx, r.Image); err != nil {
		return capsule.Job{}, fmt.Errorf("the image of the job: %w", err)
	}
	if job.Cache, err = j.volume(ctx, r); err != nil {
		return capsule.Job{}, fmt.Errorf("the cache volume of the job: %w", err)
	}
	if job.Uplink, job.Reach, err = j.Reach(r); err != nil {
		return capsule.Job{}, fmt.Errorf("what the job may reach: %w", err)
	}
	return job, nil
}

// volume gives a runner the cache volume of its repository, which no other has until this one is
// removed. A runner of no scale set is of no repository, and gets none.
//
// The store has it before the engine makes it, so nobody finds there one that no row names. It has no
// runner for its owner, since what is of a runner is removed with him.
func (j *jobs) volume(ctx context.Context, r runners.Runner) (name string, err error) {
	j.mu.Lock()
	gets := j.cached[r.ScaleSetID]
	j.mu.Unlock()
	if !gets {
		return "", nil
	}
	if err := j.Store.Update(ctx, func(tx *state.Tx) (err error) {
		name, err = tx.TakeVolume(r.ID)
		return err
	}); err != nil {
		return "", err
	}
	err = j.Engine.MakeVolume(ctx, name, engine.Owner{Instance: j.Instance, Part: engine.PartCache})
	if !errors.Is(err, engine.ErrForeignResource) {
		return name, err
	}
	// Somebody else has one of that name, which stays as it is. The next runner gets another one, or no
	// job of the repository would begin.
	if refused := j.Store.Update(ctx, func(tx *state.Tx) error { return tx.RetireVolume(name) }); refused != nil {
		return "", errors.Join(err, refused)
	}
	return "", fmt.Errorf("no job gets it any more: %w", err)
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/disk"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/hostnet"
	"github.com/rhobuild/runpool/v2/internal/isolation"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// Parts is what Run is given: what an operator asks for, and what the controller finds around it.
type Parts struct {
	File *config.File
	// Files are those of its profiles, as its ReadFiles gives them. From leaves them out.
	Files []config.Files

	Engine engine.Engine // Run closes it
	// Open gives the store that is in Folder to this controller alone, until Run closes it.
	Open func(ctx context.Context) (*state.Store, error)
	// Read gives it to whoever only looks, also while a controller has it.
	Read   func(ctx context.Context) (*state.Store, error)
	Folder string
	Image  string // of the jobs of each profile that names none, by its digest
	Root   fs.FS  // of the image that this controller runs in
	Proc   fs.FS  // the /proc of the machine

	Disks    func(ctx context.Context) ([]disk.Space, error)
	Networks func(ctx context.Context) (hostnet.Networks, error)
	News     func(ctx context.Context, changed func()) error // of those networks

	// Via carries the requests to GitHub, or nil for the network of the machine.
	Via http.RoundTripper
	// Take has the name of an instance on this machine for this program, until it is closed.
	Take func(ctx context.Context, instance string) (io.Closer, error)
	// Check finds whether this machine keeps a job in, with what makes the capsules. No job begins before.
	Check func(ctx context.Context, m capsule.Maker, a isolation.Asked) (isolation.Verdict, error)
	Log   *slog.Logger
}

// From gives the parts of this machine, for the state in a folder. Its engine has answered by then. With
// an error, which is of the engine, it gives those that need none.
func From(ctx context.Context, f *config.File, dir string, log *slog.Logger) (Parts, error) {
	ctx, enough := context.WithTimeoutCause(ctx, answers, fmt.Errorf("it did not answer in %s", answers))
	defer enough()
	p := Parts{
		File: f, Folder: dir, Image: RunnerImage, Root: os.DirFS("/"), Proc: os.DirFS("/proc"), Take: take,
		Disks: disk.New(root, dir).Measure, Networks: hostnet.Read, News: hostnet.Hear, Log: log,
		Check: func(ctx context.Context, m capsule.Maker, a isolation.Asked) (isolation.Verdict, error) {
			return isolation.New(m).Machine(ctx, a)
		},
		Read: func(ctx context.Context) (*state.Store, error) { return state.OpenReadOnly(ctx, dir) },
	}
	e, err := docker.NewEngine(ctx)
	if err != nil {
		return p, fmt.Errorf("reach the container engine: %w", err)
	}
	p.Engine = e
	p.Open = func(ctx context.Context) (*state.Store, error) { return OpenState(ctx, dir, e, log) }
	return p, nil
}

// Meet asks the engine what it is, and for the container of this program, which has to be on the network
// of its machine. When that one is wrong it gives what the engine is beside the error.
func (p Parts) Meet(ctx context.Context) (e engine.Facts, self engine.Self, err error) {
	ctx, enough := context.WithTimeoutCause(ctx, answers, fmt.Errorf("it did not answer in %s", answers))
	defer enough()
	if e, err = p.Engine.Facts(ctx); err != nil {
		return engine.Facts{}, self, fmt.Errorf("ask the engine what it is: %w", err)
	}
	self, err = onMachine(ctx, p.Engine)
	return e, self, err
}

// maker is what makes capsules on this machine, with the image that this program runs in.
func (p Parts) maker(e engine.Facts, self engine.Self) capsule.Maker {
	return capsule.Maker{Engine: p.Engine, Image: self.Image.ID, Files: p.Root, Architecture: e.Architecture}
}

// whole is all that the machine has, with why its swap could not be read.
func (p Parts) whole(e engine.Facts) (all runners.Resources, noSwap error) {
	swap, noSwap := runners.ReadSwap(p.Proc)
	return runners.Resources{NanoCPUs: e.Processors, MemoryBytes: e.Memory, SwapBytes: swap}, noSwap
}

// reserved is what of it the jobs do not get.
func reserved(f *config.File) runners.Resources {
	return runners.Resources{NanoCPUs: int64(f.Reserve.CPU), MemoryBytes: int64(f.Reserve.Memory), SwapBytes: int64(f.Reserve.Swap)}
}

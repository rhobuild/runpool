// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"fmt"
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
	"github.com/rhobuild/runpool/v2/internal/state"
)

// Parts is what Run is given: what an operator asks for, and what the controller finds around it.
type Parts struct {
	File *config.File
	// Files are those of its profiles, as its ReadFiles gives them. From leaves them out.
	Files []config.Files

	Engine engine.Engine // Run closes it
	// Open gives the store that is in Folder to this controller alone, until Run closes it.
	Open   func(ctx context.Context) (*state.Store, error)
	Folder string
	Image  string // of the jobs of each profile that names none, by its digest
	Root   fs.FS  // of the image that this controller runs in
	Proc   fs.FS  // the /proc of the machine

	Disks    func(ctx context.Context) ([]disk.Space, error)
	Networks func(ctx context.Context) (hostnet.Networks, error)
	News     func(ctx context.Context, changed func()) error // of those networks

	// Via carries the requests to GitHub, or nil for the network of the machine.
	Via http.RoundTripper
	// Check finds whether this machine keeps a job in, with what makes the capsules. No job begins before.
	Check func(ctx context.Context, m capsule.Maker, a isolation.Asked) (isolation.Verdict, error)
	Log   *slog.Logger
}

// From gives the parts of this machine, for the state in a folder. Its engine has answered by then.
func From(ctx context.Context, f *config.File, dir string, log *slog.Logger) (Parts, error) {
	ctx, enough := context.WithTimeoutCause(ctx, answers, fmt.Errorf("it did not answer in %s", answers))
	defer enough()
	e, err := docker.NewEngine(ctx)
	if err != nil {
		return Parts{}, fmt.Errorf("reach the container engine: %w", err)
	}
	return Parts{
		File: f, Engine: e, Folder: dir, Image: RunnerImage, Root: os.DirFS("/"), Proc: os.DirFS("/proc"),
		Open:  func(ctx context.Context) (*state.Store, error) { return OpenState(ctx, dir, e, log) },
		Disks: disk.New(root, dir).Measure, Networks: hostnet.Read, News: hostnet.Hear, Log: log,
		Check: func(ctx context.Context, m capsule.Maker, a isolation.Asked) (isolation.Verdict, error) {
			return isolation.New(m).Machine(ctx, a)
		},
	}, nil
}

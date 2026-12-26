// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package trial runs the skeleton on one machine: some jobs one after the
// other, each by a controller of its own, and then the same job with the
// engine taken away in the middle. It writes one line for each thing asked.
package trial

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/engine"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/machine"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
)

// The images of the trial. The first is GitHub's, unchanged and by its
// digest; the other is made on the machine.
const (
	runnerImage = "ghcr.io/actions/actions-runner:" + job.RunnerVersion + "@sha256:c42d2486c3e48af611257202bf1616cceaa916d5b56d5a1c84a5a138d206e84f"
	ownImage    = "runpool-skeleton:trial"
)

// ownLabel is on all that the trial itself makes.
const ownLabel = "io.runpool.skeleton.trial"

// ResultFile holds the lines of a cell.
const ResultFile = "result.jsonl"

// Trial is one cell.
type Trial struct {
	machine.Machine
	// Name is that of the machine, as a workflow asks for it.
	Name string
	// Image is the folder that the image is made from, and Output where all
	// that is kept goes.
	Image  string
	Output string

	lines *result.File
	// left is what the jobs did not take away, untold the jobs of which
	// nobody said it, and told how many said it.
	left, untold []string
	told         int
}

// Run does the whole cell. Each part writes its own lines, so that one that
// breaks does not take the answers of the others with it.
func (t *Trial) Run(ctx context.Context) (err error) {
	if err := os.MkdirAll(t.Output, 0o755); err != nil {
		return err
	}
	if t.lines, err = result.Create(filepath.Join(t.Output, ResultFile)); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, t.lines.Close()) }()
	if err := t.engine(ctx); err != nil {
		return err
	}
	if err := t.images(ctx); err != nil {
		return fmt.Errorf("the images: %w", err)
	}
	return errors.Join(t.jobs(ctx), t.absences(ctx))
}

func (t *Trial) line(line result.Line) error {
	_, _ = fmt.Fprintf(t.Log, "= %s: %s: %s\n", line.Name, line.Answer, line.Detail) // The file is what counts.
	return t.lines.Write(line)
}

// engine makes sure that the machine is the one that its name says.
func (t *Trial) engine(ctx context.Context) error {
	seen, err := func() (string, error) {
		system, err := machine.CurrentSystem()
		if err != nil {
			return "", err
		}
		if named := machineName(system.Version, runtime.GOARCH); named != t.Name {
			return "", fmt.Errorf("this machine is %s and not %s", named, t.Name)
		}
		version, err := t.CheckEngine(ctx)
		if err != nil {
			return "", err
		}
		kernel, err := t.Do(ctx, "uname", "--kernel-release")
		return fmt.Sprintf("Docker %s on Ubuntu %s, Linux %s", version, system.Version, strings.TrimSpace(kernel)), err
	}()
	return errors.Join(err, t.line(result.Of(result.Engine, seen, err)))
}

// machineName is how GitHub names a machine of a system and an architecture.
func machineName(version, architecture string) string {
	if architecture == "arm64" {
		return "ubuntu-" + version + "-arm"
	}
	return "ubuntu-" + version
}

// images brings the one of the job and makes our own. A build has one try,
// so what it begins from is on the machine before it.
func (t *Trial) images(ctx context.Context) error {
	base, err := baseOf(filepath.Join(t.Image, "Dockerfile"))
	if err != nil {
		return err
	}
	for _, arguments := range [][]string{
		{"pull", "--quiet", base},
		{"pull", "--quiet", runnerImage},
		{"build", "--quiet", "--tag", ownImage, t.Image},
	} {
		if _, err := t.Docker(ctx, arguments...); err != nil {
			return err
		}
	}
	return nil
}

// baseOf gives the image that a Dockerfile begins from.
func baseOf(path string) (string, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(string(text)) {
		if base, ok := strings.CutPrefix(line, "FROM "); ok {
			return strings.TrimSpace(base), nil
		}
	}
	return "", fmt.Errorf("%s names no image to begin from", path)
}

// The code that the stand-in ends with, which no program of the steps ends
// with by itself.
const jobCode = 23

// lane is the cache that the jobs share, one after the other.
const lane = "runpool-skeleton-lane"

// jobs runs every job whose engine stays, between two readings of the
// machine.
func (t *Trial) jobs(ctx context.Context) error {
	emulators, err := machine.Emulators(emulatorFolder)
	if err != nil {
		return err
	}
	if err := t.settings(ctx); err != nil {
		return err
	}
	before, unread := t.AtRest(ctx)
	var failures []error
	for _, one := range []func(context.Context) error{t.steps, t.silent, t.again} {
		failures = append(failures, one(ctx))
	}
	failures = append(failures, t.nothing(), t.clear(ctx))
	failures = append(failures, t.line(t.hostState(ctx, before, unread)))
	now, err := machine.Emulators(emulatorFolder)
	if err != nil {
		return errors.Join(append(failures, err)...)
	}
	return errors.Join(append(failures, t.line(told(result.Emulators,
		fmt.Sprintf("before: %s; after: %s", list(emulators), list(now)))))...)
}

// hostState compares the machine with the reading of it before the jobs. With no such
// reading nothing is judged, and the jobs have their answers all the same.
func (t *Trial) hostState(ctx context.Context, before machine.State, unread error) result.Line {
	if unread != nil {
		return result.Of(result.HostState, "", fmt.Errorf("%w: %w", result.ErrNoControl, unread))
	}
	changes, err := t.Settled(ctx, before)
	if err == nil && len(changes) > 0 {
		err = fmt.Errorf("%d lines are others: %s", len(changes), strings.Join(changes[:min(len(changes), 12)], "; "))
	}
	return result.Of(result.HostState, fmt.Sprintf("%d lines, the same before and after", len(before)), err)
}

// settings does once, by hand, what the first job makes the machine's Docker do: a
// network like the one that the gateways leave by, with a container on it. What such a
// network asks of the kernel stays loaded, with settings of its own, and Docker leaves
// the table where it closes the address of a container, with no rule in it. With this
// both readings of the machine have them, and one that a job changes is still seen.
func (t *Trial) settings(ctx context.Context) error {
	const name = "runpool-skeleton-first"
	for _, arguments := range [][]string{
		{"network", "create", "--label", ownLabel, "--opt", engine.Apart + "=false", name},
		{"run", "--rm", "--label", ownLabel, "--network", name, "--entrypoint", "true", runnerImage},
		{"network", "rm", name},
	} {
		if _, err := t.Docker(ctx, arguments...); err != nil {
			return err
		}
	}
	return nil
}

// emulatorFolder is where the kernel lists its emulators.
const emulatorFolder = "/proc/sys/fs/binfmt_misc"

func told(name, detail string) result.Line {
	return result.Line{Name: name, Answer: result.Told, Detail: detail}
}

func list(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// nothing says what the jobs left, all together.
func (t *Trial) nothing() error {
	var err error
	switch {
	case len(t.left) > 0:
		err = errors.New(strings.Join(t.left, "; "))
	case len(t.untold) > 0:
		err = fmt.Errorf("nobody told what is left of %s: %w", list(t.untold), result.ErrNoControl)
	case t.told == 0:
		err = fmt.Errorf("no job came to its end: %w", result.ErrNoControl)
	}
	return t.line(result.Of(result.Nothing, fmt.Sprintf("no container, network or volume is there of the %d jobs", t.told), err))
}

// clear takes away what the trial made for all of its jobs. What a job
// should have taken away itself is not touched.
func (t *Trial) clear(ctx context.Context) error {
	return errors.Join(t.removeAll(ctx, "network", ownLabel), t.removeAll(ctx, "network", controller.Kept),
		t.removeAll(ctx, "volume", ownLabel), t.removeAll(ctx, "volume", controller.Kept))
}

func (t *Trial) removeAll(ctx context.Context, kind, label string) error {
	names, err := t.Docker(ctx, kind, "ls", "--quiet", "--filter", "label="+label)
	if err != nil {
		return err
	}
	for name := range strings.FieldsSeq(names) {
		if _, err := t.Docker(ctx, kind, "rm", name); err != nil {
			return err
		}
	}
	return nil
}

// plan is what a stand-in is told in every job but the ones that are held.
func (t *Trial) plan(do, closed string) job.Plan {
	return job.Plan{Do: do, Exit: jobCode, Closed: closed}
}

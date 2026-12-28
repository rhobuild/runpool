// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package runner starts GitHub's own runner in a container, for a contract that needs
// one to take a job. It starts no capsule, so what a contract finds is of GitHub alone.
package runner

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/helper"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/tools/again"
)

// Engine is what the runners ask of the program that runs containers.
type Engine interface {
	Facts(ctx context.Context) (engine.Facts, error)
	Image(ctx context.Context, name string) (engine.Image, error)
	Pull(ctx context.Context, name, architecture string, login *engine.Login) (engine.Image, error)
	Uplink(ctx context.Context, instance string) (engine.Network, error)
	Create(ctx context.Context, c engine.Container) (id string, err error)
	Start(ctx context.Context, id string) error
	Input(ctx context.Context, id, line string) error
	Output(ctx context.Context, id string, since time.Time, b engine.Bound, each func(line []byte)) (dropped int64, err error)
	State(ctx context.Context, id string) (engine.State, error)
	Wait(ctx context.Context, id string) (engine.State, error)
	Stop(ctx context.Context, id string) error
	Owned(ctx context.Context, of engine.Owner) ([]engine.Object, error)
	Remove(ctx context.Context, o engine.Object) error
}

// instance has all that this package makes, so a call finds also what one before it left.
const instance = "runpool-contract-runners"

// limits are more than a job of the contracts uses.
var limits = engine.Limits{Processors: engine.Processor, Memory: 2 << 30, Processes: 512, Log: 1 << 20, Stop: 10 * time.Second}

// Place is an engine on which the runners of one work start.
type Place struct {
	engine  Engine
	tell    func(string)
	image   engine.Image
	network engine.Network
	runners []runner
}

// runner is one whose container has started.
type runner struct {
	name       string
	id         string // of its container
	credential secret.Text
	stopped    chan error // why its work was stopped, for Close
}

// On gives the place of an engine. Its caller calls Close in the end, whatever became of
// the rest. Open and Close give to tell what is worth a line.
func On(e Engine, tell func(string)) *Place { return &Place{engine: e, tell: tell} }

// Open makes a place ready before anybody waits for a runner: it removes what an earlier
// call left, and brings the image.
func (p *Place) Open(ctx context.Context, image string) error {
	left, err := p.engine.Owned(ctx, engine.Owner{Instance: instance})
	for _, one := range left {
		p.tell(fmt.Sprintf("an earlier call left the %s %s, which is removed", one.Kind, one.Name))
	}
	if err = errors.Join(err, p.clear(ctx)); err != nil {
		return err
	}
	facts, err := p.engine.Facts(ctx)
	if err != nil {
		return err
	}
	err = again.Do(ctx, p.tell, func(ctx context.Context) (err error) {
		p.image, err = engine.Obtain(ctx, p.engine, image, facts.Architecture, nil)
		return err
	})
	if err != nil {
		return err
	}
	if p.image.User == "" || p.image.Folder == "" {
		return fmt.Errorf("the image %s names the user %q and the folder %q, and a runner needs both", image, p.image.User, p.image.Folder)
	}
	p.tell(fmt.Sprintf("the runners start from %s on Docker %s", image, facts.Version))
	p.network, err = p.engine.Uplink(ctx, instance)
	return err
}

// Start starts a runner and gives it the credential of its one job. The work waits for what
// the runner brings, so it is stopped as soon as this one can bring no more, and Close says
// why.
func (p *Place) Start(work context.Context, stop context.CancelFunc, name string, credential secret.Text) error {
	if credential.IsZero() {
		return fmt.Errorf("the runner %s has no credential", name)
	}
	id, err := p.engine.Create(work, engine.Container{
		Name: name, Owner: engine.Owner{Instance: instance, Part: engine.PartProof}, Image: p.image.ID, Program: program(p.image),
		// A container has either every right or none, and to become the user of the image
		// takes some. The program gives all of them away before the runner starts.
		Network: p.network.ID, Rights: engine.RightsJob, Wall: engine.WallNone, Input: true, Limits: limits,
	})
	if err != nil {
		return fmt.Errorf("make the runner %s: %w", name, err)
	}
	if err := p.engine.Start(work, id); err != nil {
		return fmt.Errorf("start the runner %s: %w", name, err)
	}
	r := runner{name: name, id: id, credential: credential, stopped: make(chan error, 1)}
	p.runners = append(p.runners, r)
	// By the input it is in no argument and in no variable that the engine tells.
	if err := p.engine.Input(work, id, credential.Reveal()); err != nil {
		return fmt.Errorf("give the runner %s its credential: %w", name, err)
	}
	go p.watch(work, stop, r)
	return nil
}

// Close stops the runners, tells how each one stood and removes all that is of them. Its
// error has each runner that failed, with the reason, and what stays.
func (p *Place) Close(ctx context.Context) error {
	var failed []error
	for _, r := range p.runners {
		unseen := r.unseen() // before its stop, which is an end too
		how, err := p.stood(ctx, r)
		if err == nil {
			p.tell(how)
			err = unseen
		}
		failed = append(failed, err)
	}
	return errors.Join(append(failed, p.clear(ctx))...)
}

// clear removes what the runners of any call have on the engine, and says what stays.
func (p *Place) clear(ctx context.Context) error {
	left, err := p.engine.Owned(ctx, engine.Owner{Instance: instance})
	err = errors.Join(err, engine.RemoveAll(ctx, p.engine, left))
	if err != nil {
		return fmt.Errorf("clear the runners of the contracts: %w", err)
	}
	// What an engine was making when somebody gave up may come after the first look.
	if left, err = p.engine.Owned(ctx, engine.Owner{Instance: instance}); err != nil {
		return fmt.Errorf("clear the runners of the contracts: %w", err)
	}
	for _, one := range left {
		err = errors.Join(err, fmt.Errorf("the %s %s is still there after its removal", one.Kind, one.Name))
	}
	return err
}

// program is what the container of a runner runs. Each step replaces the one before, and
// the last one is the runner itself: its script would start it again after some errors,
// and end well after all of them.
func program(image engine.Image) []string {
	const (
		// This variable of the image makes the runner write its log beside its answers.
		noisy = "ACTIONS_RUNNER_PRINT_LOG_TO_STDOUT="
		// The engine gives what a container writes on its standard output alone.
		together = `exec "$@" 2>&1`
		// The credential goes from the input to the environment of this one process.
		take = `cd "$0" && IFS= read -r ` + helper.CredentialName + ` && export ` + helper.CredentialName + ` && exec "$@"`
	)
	return slices.Concat([]string{
		"/bin/bash", "-c", together, "runner",
		// HOME and the names are those of the user, and then the image has its say.
		"/usr/bin/setpriv", "--reuid=" + image.User, "--regid=" + image.User, "--init-groups", "--no-new-privs", "--reset-env",
		"/usr/bin/env",
	}, image.Variables, []string{
		noisy, "/bin/bash", "-c", take, image.Folder, path.Join(image.Folder, "bin", protocol.ListenerName), "run",
	})
}

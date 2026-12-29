// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/uninstall"
)

// answers is how long the container engine has for a question.
const answers = 30 * time.Second

// Uninstall shows what the instance of this machine has, and touches nothing of it.
func (c Command) Uninstall(ctx context.Context, words []string) int {
	return c.uninstall(ctx, words, installed{folder, reach})
}

// installed is what uninstall works on: the folder of the state, and the container engine.
type installed struct {
	folder string
	engine func(ctx context.Context) (engine.Engine, error)
}

func (c Command) uninstall(ctx context.Context, words []string, on installed) int {
	command := &cobra.Command{
		Use:   "uninstall",
		Short: "Show what this instance of Runpool has",
		Long: `Show what this instance of Runpool has on this machine and at GitHub: its runners,
scale sets, cache volumes and images, and each container, network and volume with
its labels. It changes nothing, and runs beside the controller.

It ends with 1 when it could not read all of it, and shows what it could.`,
	}
	c.Out = harmless{c.Out}
	return c.call(command, words, func() int {
		err := c.look(ctx, on)
		if errors.Is(err, state.ErrDiskFull) {
			err = fmt.Errorf("%w\nThe controller makes room as it starts: run `runpool serve`, stop it, and use this command again", err)
		}
		if err != nil {
			return c.fails(err, nil)
		}
		return done
	})
}

// look shows what the instance has. The state says the same after it, and SQLite may leave beside it the
// two files by which it reads one.
func (c Command) look(ctx context.Context, on installed) error {
	store, err := state.OpenReadOnly(ctx, on.folder)
	if err != nil {
		return err
	}
	defer store.Close()
	has, err := uninstall.Look(ctx, store, controller.SetBook{Store: store}.ScaleSets, on.owned)
	if err != nil {
		return err
	}
	if err := has.Write(c.Out); err != nil {
		return fmt.Errorf("show what this instance has: %w", err)
	}
	if len(has.Unread) > 0 {
		return errors.New("not all that this instance has was read")
	}
	return nil
}

// owned asks the engine what somebody has there.
func (on installed) owned(ctx context.Context, of engine.Owner) ([]engine.Object, error) {
	ctx, enough := context.WithTimeoutCause(ctx, answers, fmt.Errorf("it did not answer in %s", answers))
	defer enough()
	e, err := on.engine(ctx)
	if err != nil {
		return nil, err
	}
	defer e.Close()
	return e.Owned(ctx, of)
}

// reach gives the Docker of this machine.
func reach(ctx context.Context) (engine.Engine, error) {
	e, err := docker.NewEngine(ctx)
	if err != nil {
		return nil, err // and no engine, which a nil one of Docker would be
	}
	return e, nil
}

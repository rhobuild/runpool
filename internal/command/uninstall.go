// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"time"

	"github.com/spf13/cobra"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/uninstall"
)

// answers is how long the container engine has for a question.
const answers = 30 * time.Second

// Uninstall shows what the instance of this machine has, and touches nothing of it. With the name of the
// instance it finds all that keeps it from being removed.
func (c Command) Uninstall(ctx context.Context, words []string) int {
	return c.uninstall(ctx, words, installed{folder: folder, engine: reach, take: controller.TakeState})
}

// installed is what uninstall works on: the folder of the state, the container engine, who gives the
// place of the controller, and what carries the requests to GitHub, or nil for the network.
type installed struct {
	folder string
	engine func(ctx context.Context) (engine.Engine, error)
	take   func(ctx context.Context, dir, instance string, e controller.Engine) (*state.Store, error)
	via    http.RoundTripper
}

// removal is what an operator asks to be removed, and how.
type removal struct {
	instance, sets, path string
	stopJobs             bool
}

// What becomes of the scale sets. None of them is taken for the other one, nor for no word: a set that is
// deleted takes with it the jobs that wait for it, and one that stays is given more.
const (
	deleted = "delete"
	kept    = "keep"
)

func (c Command) uninstall(ctx context.Context, words []string, on installed) int {
	command := &cobra.Command{
		Use:   "uninstall",
		Short: "Remove this instance of Runpool, or show what it has",
		Long: `Remove this instance of Runpool, or show what it has on this machine and at GitHub: its
runners, scale sets, cache volumes and images, and each container, network and volume
with its labels.

With no --confirm it shows all of it, with the command that removes it, and changes
nothing. That runs beside the controller. It ends with 1 when it could not read all.

With --confirm the controller has to be stopped. Everything is checked before anything
goes: that all is read, that GitHub says of each scale set whether it has it, and that
no runner has a job. When one of these fails nothing is touched.`,
	}
	var asked removal
	flags := command.Flags()
	flags.StringVar(&asked.instance, "confirm", "", "remove the instance that has this `name`")
	flags.StringVar(&asked.sets, "scale-sets", "", "delete the scale sets at GitHub, or keep them there, which needs no credential: `delete|keep`")
	flags.BoolVar(&asked.stopJobs, "stop-jobs", false, "end the jobs that still run")
	flags.StringVar(&asked.path, "config", config.Path, "read the credentials that delete the scale sets from this `file`")
	command.PreRunE = func(*cobra.Command, []string) error {
		switch confirmed := flags.Changed("confirm"); {
		case confirmed && asked.instance == "": // As with a variable that nobody has set.
			return errors.New("--confirm names no instance")
		case asked.path == "":
			return errors.New("--config names no file")
		case (confirmed || flags.Changed("scale-sets")) && asked.sets != deleted && asked.sets != kept:
			return fmt.Errorf("--scale-sets has to be %s or %s", deleted, kept)
		}
		return nil
	}
	c.Out = harmless{c.Out}
	return c.call(command, words, func() int {
		var err error
		if asked.instance == "" {
			err = c.look(ctx, on)
		} else {
			err = c.remove(ctx, on, asked)
		}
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
	has, err := c.shows(ctx, store, on.owned)
	if err != nil {
		return err
	}
	which, ways, why := "one of these two", []string{deleted, kept}, "The second one leaves the scale sets at GitHub, for whoever has lost their credentials."
	if has.Damaged() {
		which, ways, why = "this one", ways[1:], "It leaves the scale sets at GitHub: a damaged state may have lost one, which nobody would delete."
	}
	fmt.Fprintf(c.Out, "\nNothing was changed. To remove this instance, stop the controller and use %s:\n", which)
	for _, sets := range ways {
		fmt.Fprintf(c.Out, "  runpool uninstall --confirm %s --scale-sets %s\n", has.Instance, sets)
	}
	fmt.Fprintln(c.Out, why)
	if len(has.Unread) > 0 {
		return errors.New("not all that this instance has was read")
	}
	return nil
}

// shows reads what the instance of a store has, and shows it.
func (c Command) shows(ctx context.Context, store *state.Store, owned func(ctx context.Context, of engine.Owner) ([]engine.Object, error)) (uninstall.Inventory, error) {
	has, err := uninstall.Look(ctx, store, controller.SetBook{Store: store}.ScaleSets, owned)
	if err != nil {
		return has, err
	}
	if err := has.Write(c.Out); err != nil {
		return has, fmt.Errorf("show what this instance has: %w", err)
	}
	return has, nil
}

// remove takes the place of the controller of an instance, and finds all that keeps it from being removed.
func (c Command) remove(ctx context.Context, on installed, asked removal) error {
	untouched := func(why error) error { return fmt.Errorf("%w\nNothing was touched", why) }
	var check uninstall.Check
	if asked.sets == deleted {
		f, err := config.Load(asked.path, on.folder, runtime.GOARCH, c.Environ)
		if err != nil {
			return untouched(fmt.Errorf("the credentials that delete the scale sets were not read. Correct what follows, or leave the sets at GitHub with --scale-sets %s:\n%w", kept, err))
		}
		remover, leave := controller.Remover(f, on.via)
		defer leave()
		check.Find = remover.Find
	}
	e, err := on.engine(ctx)
	if err != nil {
		return untouched(err)
	}
	defer e.Close()
	store, err := on.take(ctx, on.folder, asked.instance, e)
	if err != nil {
		return untouched(err)
	}
	defer store.Close()
	check.Busy, check.StopJobs = capsule.Maker{Engine: e}.Busy, asked.stopJobs
	if err := c.check(ctx, store, limited{e}, check); err != nil {
		return untouched(err)
	}
	return untouched(errors.New("nothing keeps this instance from being removed, and this version does not remove it yet"))
}

// check shows what the instance of a store has, and gives what keeps it from being removed. Each question
// has a limit of its own.
func (c Command) check(ctx context.Context, store *state.Store, e limited, by uninstall.Check) error {
	has, err := c.shows(ctx, store, e.Owned)
	if err != nil {
		return err
	}
	fmt.Fprint(c.Out, `
Everything is checked first. That takes more than a minute while a runner waits for a job,
since only its silence says that it has none.
`)
	known, err := by.Know(ctx, has)
	if err != nil {
		return err
	}
	known.Write(c.Out)
	return nil
}

// owned asks the engine of the machine what somebody has there, by a connection for this alone.
func (on installed) owned(ctx context.Context, of engine.Owner) ([]engine.Object, error) {
	e, err := on.engine(ctx)
	if err != nil {
		return nil, err
	}
	defer e.Close()
	return limited{e}.Owned(ctx, of)
}

// limited is an engine that has to say in time what somebody has there.
type limited struct{ engine.Engine }

func (e limited) Owned(ctx context.Context, of engine.Owner) ([]engine.Object, error) {
	ctx, enough := context.WithTimeoutCause(ctx, answers, fmt.Errorf("it did not answer in %s", answers))
	defer enough()
	return e.Engine.Owned(ctx, of)
}

// reach gives the Docker of this machine.
func reach(ctx context.Context) (engine.Engine, error) {
	ctx, enough := context.WithTimeoutCause(ctx, answers, fmt.Errorf("it did not answer in %s", answers))
	defer enough()
	e, err := docker.NewEngine(ctx)
	if err != nil {
		return nil, err // and no engine, which a nil one of Docker would be
	}
	return e, nil
}

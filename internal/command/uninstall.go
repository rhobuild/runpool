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
	"github.com/rhobuild/runpool/v2/internal/compose"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/uninstall"
)

// installed is what uninstall works on: the folder of the state, the container engine, who gives the
// place of the controller, who removes what a check of the machine left, and what carries the requests to
// GitHub, or nil for the network.
type installed struct {
	folder string
	engine func(ctx context.Context) (engine.Engine, error)
	take   func(ctx context.Context, dir, instance string, e controller.Engine) (*state.Store, error)
	sweep  func(ctx context.Context, e engine.Engine) error
	via    http.RoundTripper
}

// removal is what an operator asks to be removed, and how.
type removal struct {
	instance, sets, path string
	stopJobs             bool
}

// What becomes of the scale sets. None of them is taken for the other one, nor for no word: nobody
// serves the jobs of a set that stays, and what becomes of those that wait for one that is deleted is not
// measured.
const (
	deleted = "delete"
	kept    = "keep"
)

// uninstall shows what the instance of this machine has, and touches nothing of it. With the name of the
// instance it removes all of it, once it found nothing that keeps it.
func (c Command) uninstall(on installed) *cobra.Command {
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
no runner has a job. When one of these fails nothing is touched.

Then all of it goes, and the state last. An image stays that this machine had before, that
somebody has given a name since, or that something else here needs. When something fails,
or the command is killed, the same command goes on from there.`,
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
	command.RunE = does(func(ctx context.Context) int {
		var err error
		if asked.instance == "" {
			err = c.look(ctx, on)
		} else {
			err = c.remove(ctx, on, asked)
		}
		if errors.Is(err, state.ErrDiskFull) {
			err = fmt.Errorf("%w\nThe controller makes room as it starts: start it with `%s`, stop it with `%s`, and use this command again", err, compose.Up, compose.Down)
		}
		if err != nil {
			return c.fails(err, nil)
		}
		return done
	})
	return command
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
	fmt.Fprintf(c.Out, "\nNothing was changed. To remove this instance, stop the controller with `%s`, and then use %s:\n", compose.Down, which)
	for _, sets := range ways {
		fmt.Fprintf(c.Out, "  %s uninstall --confirm %s --scale-sets %s\n", compose.Run, has.Instance, sets)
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

// remove takes the place of the controller of an instance, and removes all that it has once nothing keeps it.
func (c Command) remove(ctx context.Context, on installed, asked removal) error {
	untouched := func(why error) error { return fmt.Errorf("%w\nNothing was touched", why) }
	by := uninstall.Remover{Check: uninstall.Check{StopJobs: asked.stopJobs}, Out: c.Out}
	if asked.sets == deleted {
		f, err := config.Load(asked.path, on.folder, runtime.GOARCH, c.Environ)
		if err != nil {
			return untouched(fmt.Errorf("the credentials that delete the scale sets were not read. Correct what follows, or leave the sets at GitHub with --scale-sets %s:\n%w", kept, err))
		}
		github := controller.NewRemover(f, on.via)
		defer github.Close()
		by.Find, by.GitHub, by.Delete = github.Find, github.Runners, github.Delete
	}
	reached, err := on.engine(ctx)
	if err != nil {
		return untouched(err)
	}
	defer reached.Close()
	if by.Store, err = on.take(ctx, on.folder, asked.instance, reached); err != nil {
		return untouched(err)
	}
	defer by.Store.Close()
	by.Taken = time.Now()
	e := limited{reached}
	capsules := capsule.Maker{Engine: e}
	by.Engine, by.Busy = e, capsules.Busy
	by.Stop = func(ctx context.Context, runner string) error { return capsules.Stop(ctx, asked.instance, runner) }
	by.Sweep = func(ctx context.Context) error { return on.sweep(ctx, reached) }
	if by.Facts, err = e.Facts(ctx); err != nil {
		return untouched(fmt.Errorf("ask the container engine what it is: %w", err))
	}
	has, known, err := c.check(ctx, by)
	if err != nil {
		return untouched(err)
	}
	fmt.Fprintln(c.Out, "\nNothing keeps this instance, so it goes now. That may take some minutes.")
	if err := by.Remove(ctx, has, known); err != nil {
		return fmt.Errorf("%w\nNot all of this instance was removed. Use the same command again: it goes on from there", err)
	}
	fmt.Fprintf(c.Out, "\nThe instance %s is removed.\n", has.Instance)
	if asked.sets == kept && len(has.Sets) > 0 {
		fmt.Fprintln(c.Out, "The scale sets above are still at GitHub, and nobody serves the jobs that it gives them. It forgets their runners by itself.")
	}
	fmt.Fprintf(c.Out, "What it was installed with stays: the image of Runpool, the configuration, the secrets, and the volume of its service, with the container when that was only stopped. "+
		"Remove both, or a controller that starts again makes a new instance:\n  %s --volumes\n", compose.Down)
	return nil
}

// check shows what an instance has, and gives what keeps it from being removed.
func (c Command) check(ctx context.Context, by uninstall.Remover) (has uninstall.Inventory, known uninstall.Known, err error) {
	if has, err = c.shows(ctx, by.Store, by.Engine.Owned); err != nil {
		return has, known, err
	}
	fmt.Fprint(c.Out, `
Everything is checked first. That takes more than a minute while a runner waits for a job,
since only its silence says that it has none.
`)
	if known, err = by.Know(ctx, has); err != nil {
		return has, known, err
	}
	known.Write(c.Out)
	return has, known, nil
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

// reach gives the Docker of this machine.
func reach(ctx context.Context) (engine.Engine, error) {
	e, err := asks(ctx, docker.NewEngine)
	if err != nil {
		return nil, err // and no engine, which a nil one of Docker would be
	}
	return e, nil
}

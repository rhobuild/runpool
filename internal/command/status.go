// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// How long the disk has for an answer. A health check waits for no more than some seconds.
const (
	alives = 5 * time.Second
	looks  = 30 * time.Second
)

// Status says how the instance of this machine is, by its state and its configuration alone. It asks
// neither the container engine nor GitHub, so it answers also while they do not. The state says the same
// after it, and SQLite may leave beside it the two files by which it reads one.
func (c Command) Status(ctx context.Context, words []string) int {
	return c.status(ctx, words, looked{folder, os.DirFS("/proc")})
}

// looked is what status looks at beside the configuration: the folder of the state, and /proc.
type looked struct {
	folder string
	proc   fs.FS
}

func (c Command) status(ctx context.Context, words []string, at looked) int {
	command := &cobra.Command{
		Use:   "status",
		Short: "Say whether the controller is alive, and whether something needs a person",
		Long: `Answer a question about the controller of this machine, from its state and its
configuration alone. It asks neither the container engine nor GitHub.

--alive is for whatever starts the controller again: it ends with 1 only for what a new
start may mend, when the controller gives no sign of life. A start needs some minutes
before the first one.

--check is for whoever answers for the machine: it ends with 1 when something needs a
person, with one line for each thing, which begins with its code. With nothing to say it
prints nothing. It has to run on the network of the machine, as the controller does, or
it takes that one for stopped.

Both end with 1 also when they cannot read the state, and say why.`,
	}
	path, flags := configured(command), command.Flags()
	alive := flags.Bool("alive", false, "say whether the controller gives signs of life")
	flags.Bool("check", false, "name each thing that needs a person")
	command.MarkFlagsMutuallyExclusive("alive", "check")
	command.MarkFlagsOneRequired("alive", "check")
	c.Out = harmless{c.Out}
	return c.call(command, words, func() int {
		if *alive {
			silent, err := inTime(ctx, alives, "the state is in "+at.folder, at.silent)
			if err == nil && len(silent) > 0 {
				err = fmt.Errorf("the controller does not run, or stands still: no sign of life came of late from %s. "+
					"Start it again, and see in its log why", strings.Join(silent, ", "))
			}
			if err != nil {
				return c.fails(err, nil)
			}
			return done
		}
		where := fmt.Sprintf("the state is in %s, and the configuration is %s", at.folder, *path)
		all, err := inTime(ctx, looks, where, func(ctx context.Context) ([]controller.Attention, error) { return c.needs(ctx, *path, at) })
		if err != nil {
			return c.fails(err, nil)
		}
		for _, one := range all {
			c.names(one)
		}
		if len(all) > 0 {
			return failed
		}
		return done
	})
}

// inTime gives what a look at the disk finds, unless that takes too long. Then it says where all is that was
// looked at.
func inTime[T any](ctx context.Context, limit time.Duration, where string, look func(ctx context.Context) (T, error)) (T, error) {
	ctx, enough := context.WithTimeoutCause(ctx, limit, fmt.Errorf("the disk gave no answer in %s: %s", limit, where))
	defer enough()
	found, err := controller.Within(ctx, look)
	if err != nil && ctx.Err() != nil { // SQLite says of a limit that it was interrupted.
		err = context.Cause(ctx)
	}
	return found, err
}

// silent gives the loops of the controller with no sign of life, and reads nothing else: no new start
// mends whatever else may be wrong.
func (at looked) silent(ctx context.Context) (names []string, err error) {
	store, err := state.OpenReadOnly(ctx, at.folder)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	err = store.View(ctx, func(v *state.View) error {
		loops, err := v.Loops()
		for _, one := range controller.Stopped(loops, time.Now()) {
			names = append(names, string(one.Name))
		}
		return err
	})
	return names, err
}

// needs gives what needs a person: in the state, and in the configuration as it is now.
func (c Command) needs(ctx context.Context, path string, at looked) ([]controller.Attention, error) {
	now := controller.Configured{Path: path}
	if now.File, now.Refused = config.Load(path, at.folder, runtime.GOARCH, c.Environ); now.Refused == nil {
		now.Files = now.File.ReadFiles(path)
	}
	store, err := state.OpenReadOnly(ctx, at.folder)
	if errors.Is(err, state.ErrNoState) {
		return now.Attention(controller.NotStarted(err), state.Engine{}), nil
	}
	if err != nil {
		return nil, err
	}
	defer store.Close()
	// What a damaged state has lost is in no answer, and SQLite may give no error. No controller starts with it,
	// nor with one whose instance has the name of none.
	if err := cmp.Or(controller.Named(store.Instance()), store.Intact(ctx)); err != nil {
		return nil, err
	}
	var seen controller.Seen
	if err := store.View(ctx, func(v *state.View) (err error) { seen, err = controller.See(v); return err }); err != nil {
		return nil, err
	}
	running, err := controller.Running(at.proc, store.Instance())
	if err != nil {
		return nil, err
	}
	return now.Attention(seen.Attention(running), seen.Host.Engine), nil
}

// names prints one thing in one line, its code first.
func (c Command) names(one controller.Attention) {
	line := one.Code + ": "
	if one.About != "" {
		line += one.About + ": "
	}
	line += one.Message
	if !one.Since.IsZero() {
		line += ", since " + one.Since.UTC().Format(time.RFC3339)
	}
	fmt.Fprintln(c.Out, line)
}

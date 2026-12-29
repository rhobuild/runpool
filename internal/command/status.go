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
	"github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/status"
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
		Short: "Say how the controller of this machine is",
		Long: `Say how Runpool is on this machine, from its state and its configuration alone. It asks
neither the container engine nor GitHub, so it answers also while they do not.

With no option it prints a page for a person: what needs one and what to do about it,
whether new jobs begin, the room of the machine, the addresses that it serves, the
runners, the images and the last jobs. It ends with 0 whatever that says. Its words may
change at any time, so a program asks with one of these.

--alive is for whatever starts the controller again: it ends with 1 only for what a new
start may mend, when the controller gives no sign of life. A start needs some minutes
before the first one.

--check is for whoever answers for the machine: it ends with 1 when something needs a
person, with one line for each thing, which begins with its code. With nothing to say it
prints nothing.

--json is for a program that shows how the machine is, or keeps it: one document with
all that is known, also of what needs a person, and of the cache volumes and the loops of
the controller, which the page leaves out. It ends with 0 whatever that says. Its fields
are in docs/reference/status-v3.schema.json of the source of this version.

All but --alive have to run on the network of the machine, as the controller does, or
they take that one for stopped. Each ends with 1 when it cannot read the state, and says
why.`,
	}
	path, flags := configured(command), command.Flags()
	alive := flags.Bool("alive", false, "say whether the controller gives signs of life")
	check := flags.Bool("check", false, "name each thing that needs a person")
	document := flags.Bool("json", false, "print all that is known, as a document of JSON")
	command.MarkFlagsMutuallyExclusive("alive", "check", "json")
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
		all, err := inTime(ctx, looks, where, func(ctx context.Context) (status.Known, error) { return c.known(ctx, *path, at) })
		now := time.Now()
		switch {
		case err != nil:
		case *check:
			for _, one := range all.Attention {
				c.names(one)
			}
			if len(all.Attention) > 0 {
				return failed
			}
		case *document:
			err = status.Of(all, now).WriteJSON(c.Out)
		default:
			err = status.Of(all, now).WritePage(c.Out, now)
		}
		if err != nil {
			return c.fails(err, nil)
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

// known reads the configuration as it is now, and all of the state in one look.
func (c Command) known(ctx context.Context, path string, at looked) (status.Known, error) {
	now := controller.Configured{Path: path}
	if now.File, now.Refused = config.Load(path, at.folder, runtime.GOARCH, c.Environ); now.Refused == nil {
		now.Files = now.File.ReadFiles(path)
	}
	k := status.Known{Version: c.Version.Version, Config: now, Floor: docker.Floor}
	store, err := state.OpenReadOnly(ctx, at.folder)
	if errors.Is(err, state.ErrNoState) {
		k.Attention = now.Attention(controller.NotStarted(err), state.Engine{})
		return k, nil
	}
	if err != nil {
		return k, err
	}
	defer store.Close()
	// What a damaged state has lost is in no answer, and SQLite may give no error. No controller starts with it,
	// nor with one whose instance has the name of none.
	if err := cmp.Or(controller.Named(store.Instance()), store.Intact(ctx)); err != nil {
		return k, err
	}
	var seen controller.Seen
	if err := store.View(ctx, func(v *state.View) (err error) {
		if seen, err = controller.See(v); err != nil {
			return err
		}
		if k.Volumes, err = v.Volumes(); err != nil {
			return err
		}
		k.History, k.Total, err = v.History(status.LastJobs)
		return err
	}); err != nil {
		return k, err
	}
	k.Seen, k.Instance, k.Supported = &seen, store.Instance(), docker.Supports(seen.Host.Engine.Version)
	if k.Running, err = controller.Running(at.proc, k.Instance); err != nil {
		return k, err
	}
	k.Attention = now.Attention(seen.Attention(k.Running), seen.Host.Engine)
	return k, nil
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

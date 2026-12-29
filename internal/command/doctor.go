// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"context"
	"fmt"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/doctor"
)

// Doctor says what would keep a controller from serving on this machine all that the configuration asks for.
// It changes nothing that either says, and nothing at GitHub. SQLite leaves two files beside a state that it
// reads, which the next start takes up.
func (c Command) Doctor(ctx context.Context, words []string) int {
	return c.doctor(ctx, words, doctor.Machine{Folder: folder, From: controller.From})
}

func (c Command) doctor(ctx context.Context, words []string, machine doctor.Machine) int {
	command := &cobra.Command{
		Use:   "doctor",
		Short: "Judge the configuration, this machine and what GitHub answers before a controller serves",
		Long: `Judge the configuration, with each file that it names, this machine and what GitHub has at
each address, as the controller does when it starts, and say what a person has to know
before it serves. It has to run in a container like that of the controller: with the same
mounts, network_mode: host and the label io.runpool.controller=true, as "docker compose
run --rm" with the service of the controller gives it.

It asks GitHub by the credentials of the configuration, and changes nothing there. It says
which addresses they open, by which word a workflow gets each profile, and which scale
sets a controller would make, keep and take away.

While no controller runs it also checks that a job stays in its networks and in its
limits. For some minutes that starts containers which try to get out, and opens a port
of this machine. It removes all of them. Beside a controller it tells what the state says
of that one and of its check.

It ends with 0 when nothing that it looked at keeps a controller from serving all that
the configuration asks for, also with a warning, and with 1 when something does or could
not be looked at. It asks nothing of the registries of the images, so it does not know
whether they take the credentials, nor whether the jobs of each profile work in its image.`,
	}
	path := configured(command)
	alone := command.Flags().Bool("config-only", false, "look at the configuration and its files alone, and not at this machine or at GitHub")
	c.Out = harmless{c.Out}
	return c.call(command, words, func() int {
		var report doctor.Report
		tell := func(one doctor.Finding) {
			c.finds(one)
			report = append(report, one)
		}
		f, files := doctor.File{Path: *path, Folder: machine.Folder, Architecture: runtime.GOARCH, Environ: c.Environ}.Look(ctx, tell)
		if *alone {
			fmt.Fprintln(c.Out, "Only the configuration was looked at. This machine, GitHub and the registries of the images were asked nothing.")
		} else {
			// The first signal has the check remove what it made, and a second one ends the program at once.
			ctx, release := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT)
			defer release()
			context.AfterFunc(ctx, release)
			fmt.Fprintln(c.Out, "This machine and GitHub are next. While no controller runs, the check of this machine may take some minutes.")
			machine.Look(ctx, f, files, tell)
			fmt.Fprintln(c.Out, "The registries of the images were asked nothing: whether they take the credentials, and whether the jobs of each profile "+
				"work in its image, shows once a controller serves.")
		}
		if report.Failed() {
			return failed
		}
		return done
	})
}

// finds prints a finding after its verdict, with all of its lines below one another.
func (c Command) finds(one doctor.Finding) {
	const verdict = "%-15s"
	fmt.Fprintf(c.Out, verdict+"%s: %s\n", one.Verdict, one.About, strings.ReplaceAll(one.Message, "\n", "\n"+fmt.Sprintf(verdict, "")))
}

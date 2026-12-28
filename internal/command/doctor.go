// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"context"
	"fmt"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rhobuild/runpool/v2/internal/doctor"
)

// Doctor says what would keep a controller from serving all that the configuration asks for, and changes nothing.
func (c Command) Doctor(ctx context.Context, words []string) int {
	return c.doctor(ctx, words, folder)
}

func (c Command) doctor(ctx context.Context, words []string, folder string) int {
	command := &cobra.Command{
		Use:   "doctor",
		Short: "Judge the configuration and this machine before a controller serves",
		Long: `Judge the configuration, with each file that it names, as the controller does when it
starts, and say what a person has to know before it serves.

It ends with 0 when nothing that it looked at keeps a controller from serving all that
the configuration asks for, also with a warning, and with 1 when something does or could
not be looked at. It asks neither GitHub nor a registry, so it does not know whether they
take the credentials, nor whether the jobs of each profile work in its image.`,
	}
	path := configured(command)
	alone := command.Flags().Bool("config-only", false, "look at the configuration and its files alone, and not at this machine")
	c.Out = harmless{c.Out}
	return c.call(command, words, func() int {
		var report doctor.Report
		tell := func(one doctor.Finding) {
			c.finds(one)
			report = append(report, one)
		}
		doctor.File{Path: *path, Folder: folder, Architecture: runtime.GOARCH, Environ: c.Environ}.Look(ctx, tell)
		if *alone {
			fmt.Fprintln(c.Out, "Only the configuration was looked at. This machine, GitHub and the registries of the images were asked nothing.")
		} else {
			tell(doctor.Finding{Verdict: doctor.NotLookedAt, About: "the machine", Message: "nothing judges it yet: use --config-only"})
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

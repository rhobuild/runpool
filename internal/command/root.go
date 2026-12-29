// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"cmp"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rhobuild/runpool/v2/internal/compose"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/doctor"
)

// commands are all that an operator may type, each with what it works with on his machine.
func (c Command) commands() []*cobra.Command {
	return []*cobra.Command{
		c.serve(served{folder, controller.From, controller.Run}),
		c.doctor(doctor.Machine{Folder: folder, From: controller.From}),
		c.status(looked{folder, os.DirFS("/proc")}),
		c.uninstall(installed{folder: folder, engine: reach, take: controller.TakeState, sweep: controller.Sweep}),
		c.migrate(),
	}
}

// Tree gives the program with all of its commands, for whoever writes a page of them.
func (c Command) Tree() *cobra.Command { return c.root(c.commands()...) }

// root is the program with these commands and no other: Cobra adds one for help and one for the completions
// of a shell, unless it is told not to.
func (c Command) root(commands ...*cobra.Command) *cobra.Command {
	root := &cobra.Command{
		Use:   "runpool",
		Short: "Run self-hosted runners of GitHub Actions on this machine",
		Long: `Run self-hosted runners of GitHub Actions on this machine. Each job gets a fresh one, which
is removed after it.

A command ends with 0 for a yes, with 1 for a no or when it failed, and with 2 when it was
typed wrongly.`,
		Args: optionsAlone, SilenceErrors: true, SilenceUsage: true,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
	}
	root.SetHelpCommand(&cobra.Command{Hidden: true}) // It has no name, so no word calls it.
	root.SetFlagErrorFunc(wrongOption)
	// Cobra tells whoever reads the help to type the name of the program, which starts nothing on his machine.
	root.SetUsageTemplate(strings.Replace(root.UsageTemplate(), "{{.CommandPath}} [command] --help", compose.Run+" [command] --help", 1))
	root.SetOut(c.Out)
	root.SetErr(c.Err)
	asked := root.Flags().Bool("version", false, "print the version, the commit and the platform of this program")
	root.RunE = func(*cobra.Command, []string) error {
		if !*asked {
			return root.Help()
		}
		return ended(c.tellsVersion())
	}
	root.AddCommand(commands...)
	for _, one := range commands {
		if one.Args == nil { // Cobra takes any word then.
			one.Args = optionsAlone
		}
	}
	return root
}

// tellsVersion says which program this is, in one line.
func (c Command) tellsVersion() int {
	commit := cmp.Or(c.Version.Commit, "unknown") // as Go leaves it out where it saw no history
	if _, err := fmt.Fprintf(c.Out, "runpool %s, commit %s, %s/%s\n", c.Version.Version, commit, runtime.GOOS, runtime.GOARCH); err != nil {
		return c.fails(err, nil)
	}
	return done
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package command is what an operator types: each command has a file and a method of its own, which
// gives the code that the program ends with.
package command

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/rhobuild/runpool/v2/internal/version"
)

// Command is the program as it was started.
type Command struct {
	Out, Err io.Writer
	Environ  []string // in the form of os.Environ
	Version  version.Info
}

// The codes that a program ends with. One that a second signal ends has another, which says so.
const (
	done     = 0
	failed   = 1
	mistyped = 2
)

// folder is where the state is. No option and no variable names another.
const folder = "/var/lib/runpool/state"

// call judges the words that were typed after the name of a command, and has it work once they hold.
// Every command goes through it, so a wrong word has one code in all of them. Whatever Cobra refuses is
// a wrong word, and what a hook of the command does too: the work comes after both, and gives its own code.
func (c Command) call(command *cobra.Command, words []string, work func() int) int {
	code := done
	command.Run = func(*cobra.Command, []string) { code = work() }
	if command.Args == nil { // Cobra takes any word then.
		command.Args = optionsAlone
	}
	root := &cobra.Command{Use: "runpool", SilenceErrors: true, SilenceUsage: true}
	root.AddCommand(command)
	root.SetOut(c.Out)
	root.SetErr(c.Err)
	root.SetFlagErrorFunc(wrongOption)
	root.SetArgs(append([]string{command.Name()}, words...))
	if err := root.Execute(); err != nil {
		fmt.Fprintf(c.Err, "runpool: %v\nrun '%s --help' for its usage\n", err, command.CommandPath())
		return mistyped
	}
	return code
}

// optionsAlone refuses every other word, and repeats none: it may be a secret.
func optionsAlone(_ *cobra.Command, others []string) error {
	if n := len(others); n > 0 {
		return fmt.Errorf("it takes options alone, and the words beside them are %d", n)
	}
	return nil
}

// wrongOption tells of an option no more than its name after two dashes. After a single one Cobra takes
// each letter for an option, and what it says then has the value too, which may be a secret.
func wrongOption(_ *cobra.Command, why error) error {
	if unknown, is := errors.AsType[*pflag.NotExistError](why); is && unknown.GetSpecifiedShortnames() == "" {
		return why
	}
	if _, is := errors.AsType[*pflag.ValueRequiredError](why); is {
		return why
	}
	return errors.New("an option is not written as its usage says")
}

// tells is how long the last word of a command may take. It needs no time when somebody takes it.
const tells = 2 * time.Second

// fails says why a command ended, also in its log when it has one, and gives the code for that. The
// command may have ended because nobody takes its text any more, so that holds no end.
func (c Command) fails(why error, log *slog.Logger) int {
	told := make(chan struct{})
	go func() {
		defer close(told)
		fmt.Fprintln(harmless{c.Err}, "runpool:", why)
		if log != nil {
			log.Error("the controller ended", "error", why)
		}
	}()
	select {
	case <-told:
	case <-time.After(tells):
	}
	return failed
}

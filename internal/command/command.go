// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package command is what an operator types: one tree of commands, each in a file of its own, and one
// function that runs what was typed and gives the code that the program ends with.
package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/rhobuild/runpool/v2/internal/compose"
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

// Run does what the words after the name of the program ask for, and gives the code to end with. The
// program has to end at once then: what hangs in a command is left as it is.
func (c Command) Run(ctx context.Context, words []string) int {
	return c.run(ctx, words, c.commands()...)
}

// run has one of these commands work, once all the words hold. Whatever is refused before that was typed
// wrongly, also by a hook of the command.
func (c Command) run(ctx context.Context, words []string, commands ...*cobra.Command) int {
	root := c.root(commands...)
	typed := root
	for _, one := range commands {
		if len(words) > 0 && words[0] == one.Name() {
			typed = one
		}
	}
	var beside error // the help, whose words Cobra does not judge
	shows := root.HelpFunc()
	root.SetHelpFunc(func(asked *cobra.Command, _ []string) {
		if beside = asked.ValidateArgs(asked.Flags().Args()); beside == nil {
			shows(asked, nil)
		}
	})
	err := overlooked(words, typed == root)
	if err == nil {
		root.SetArgs(words)
		err = root.ExecuteContext(ctx)
	}
	if err == nil {
		err = beside
	}
	if code, worked := errors.AsType[ended](err); worked {
		return int(code)
	}
	if err != nil {
		fmt.Fprintf(c.Err, "runpool: %v\nrun '%s --help' for its usage\n", err, strings.Replace(typed.CommandPath(), root.Name(), compose.Run, 1))
		return mistyped
	}
	return done
}

// ended is the code of a command that did its work. It goes through Cobra as an error, so its type tells it
// from a word that Cobra refuses.
type ended int

func (e ended) Error() string { return fmt.Sprintf("the command ended with %d", int(e)) }

// does has a command do this work, and end with the code that it gives.
func does(work func(ctx context.Context) int) func(*cobra.Command, []string) error {
	return func(command *cobra.Command, _ []string) error { return ended(work(command.Context())) }
}

// overlooked refuses what Cobra would take. It looks for a command behind any option, and has some of its own
// that no help tells of, which complete a line in a shell. It also passes over the options of Go's tests.
func overlooked(words []string, noCommand bool) error {
	for _, typed := range words {
		switch {
		case noCommand && !strings.HasPrefix(typed, "-"):
			return errors.New("the first word has to be one of its commands")
		case strings.HasPrefix(typed, "-test."):
			return errMiswritten
		}
	}
	return nil
}

// optionsAlone refuses every other word, and repeats none: it may be a secret.
func optionsAlone(_ *cobra.Command, others []string) error {
	if n := len(others); n > 0 {
		return fmt.Errorf("it takes options alone, and the words beside them are %d", n)
	}
	return nil
}

var errMiswritten = errors.New("an option is not written as its usage says")

// wrongOption tells of an option no more than its name after two dashes. After a single one Cobra takes
// each letter for an option, and what it says then has the value too, which may be a secret.
func wrongOption(_ *cobra.Command, why error) error {
	if unknown, is := errors.AsType[*pflag.NotExistError](why); is && unknown.GetSpecifiedShortnames() == "" {
		return why
	}
	if _, is := errors.AsType[*pflag.ValueRequiredError](why); is {
		return why
	}
	return errMiswritten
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

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"context"
	"fmt"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/rhobuild/runpool/v2/internal/compose"
	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/migration/translate"
)

// migrate writes the configuration of version 2 that asks for what one of 1.x asked for. It opens that
// file alone, and changes none.
func (c Command) migrate() *cobra.Command {
	command := &cobra.Command{
		Use:   "migrate",
		Short: "Translate a configuration of Runpool 1.x",
		Long: `Read a configuration of Runpool 1.x and write the one of version 2 on standard output,
for a machine as this one is. What a person has to look at goes to standard error, with
the lines of the old file, and so does each field that version 2 does not have. It
changes no file, and reads neither a secret nor any file that the configuration names.

Send its output to another file, and never over the old one, which the shell would empty
before it is read. This does nothing when config-2.yaml has something already, such as
your corrections:

    ` + compose.Migrate + `

It ends with 0 when version 2 takes the new file as it is, and with 1 when a person has
to correct something in it first or when nothing could be translated.`,
	}
	path := configured(command)
	command.RunE = does(func(context.Context) int { return c.translate(*path) })
	return command
}

func (c Command) translate(path string) int {
	data, err := config.Read(path)
	if err != nil {
		return c.fails(err, nil)
	}
	result, err := translate.Config(path, data, runtime.GOARCH)
	if err != nil {
		return c.fails(fmt.Errorf("nothing is translated, since not all of the file is read for certain. "+
			"Correct this, also in a copy that --config names, and ask again:\n%w", err), nil)
	}
	// The file of 1.x was refused if it had a character that a terminal obeys.
	if _, err := c.Out.Write(result.File); err != nil {
		return c.fails(fmt.Errorf("the new file is not whole: %w", err), nil)
	}
	told := harmless{c.Err}
	fmt.Fprintf(told, "Look at this, by the lines of the old file:\n\n")
	for _, notice := range result.Notices {
		fmt.Fprintln(told, notice)
	}
	if len(result.Removed) > 0 {
		fmt.Fprintf(told, "\nVersion 2 does not have these fields:\n\n")
	}
	for _, field := range result.Removed {
		fmt.Fprintln(told, field)
	}
	if result.ValidationErr != nil {
		return c.fails(fmt.Errorf("version 2 does not take the new file yet. Correct this in it:\n%w", result.ValidationErr), nil)
	}
	return done
}

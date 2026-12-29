// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command runpool runs self-hosted runners of GitHub Actions on one machine, each job in a fresh one.
//
// It is the first process of its container. What it is told, by words and by signals, is of
// internal/command, which gives the code to end with. A command that hears no signal ends at once by the
// first one, with 128 and its number, as Go ends the first process of a container.
package main

import (
	"context"
	"os"

	"github.com/rhobuild/runpool/v2/internal/command"
	"github.com/rhobuild/runpool/v2/internal/version"
)

func main() {
	c := command.Command{Out: os.Stdout, Err: os.Stderr, Environ: os.Environ(), Version: version.Read()}
	os.Exit(c.Run(context.Background(), os.Args[1:])) //nolint:forbidigo // the first context of the program
}

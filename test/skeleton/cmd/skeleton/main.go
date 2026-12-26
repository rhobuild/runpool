// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command skeleton tries the shape of version 2 on one machine that GitHub
// hosts: it installs the engine, builds the static iptables and the image,
// runs the trial, and judges what the trial wrote.
//
// It ends with 0 when all holds, 1 when something does not, 2 when it could
// not run, and 3 when something was not judged.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/iptables"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/machine"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/trial"
)

// The codes that the command ends with.
const (
	holds     = 0
	fails     = 1
	notRun    = 2
	notJudged = 3
)

const usage = `usage: skeleton VERB [flags]
  install                                    put the exact engine on this machine
  iptables -output DIR [-architecture ARCH]  build the static iptables
  image -tools DIR -output DIR [-architecture ARCH]
                                             gather all that the image is made from
  run -machine NAME -image DIR -output DIR   run the trial
  read -from DIR [-summary FILE]             judge what the trial wrote
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM) //nolint:forbidigo // the first context of the program
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, arguments []string, out, log io.Writer) int {
	if len(arguments) == 0 {
		_, _ = fmt.Fprint(log, usage) // The code says it too.
		return notRun
	}
	flags := flag.NewFlagSet(arguments[0], flag.ContinueOnError)
	flags.SetOutput(log)
	architecture := flags.String("architecture", runtime.GOARCH, "the architecture to build for")
	output := flags.String("output", "", "the folder to write, which is not there yet")
	tools := flags.String("tools", "", "the folder of the static iptables")
	image := flags.String("image", "", "the folder that the image is made from")
	name := flags.String("machine", "", "the machine, as a workflow asks for it")
	from := flags.String("from", "", "the folder that the trial wrote")
	summary := flags.String("summary", "", "a file to add the table to")
	if err := flags.Parse(arguments[1:]); err != nil || flags.NArg() > 0 {
		_, _ = fmt.Fprint(log, usage) // The code says it too.
		return notRun
	}
	m := machine.Machine{Log: log}
	var err error
	switch arguments[0] {
	case "install":
		if err = machine.Allowed(os.Getenv); err == nil {
			err = m.Install(ctx)
		}
	case "iptables":
		if err = needed(*output); err == nil {
			err = iptables.Build(ctx, m.Docker, http.DefaultClient, *architecture, *output)
		}
	case "image":
		if err = needed(*tools, *output); err == nil {
			err = gather(ctx, m, *architecture, *tools, *output)
		}
	case "run":
		if err = errors.Join(needed(*name, *image, *output), machine.Allowed(os.Getenv)); err == nil {
			err = (&trial.Trial{Machine: m, Name: *name, Image: *image, Output: *output}).Run(ctx)
		}
	case "read":
		if err = needed(*from); err == nil {
			return read(*from, *summary, out, log)
		}
	default:
		err = fmt.Errorf("no verb %q: run it with none to read them all", arguments[0])
	}
	if err != nil {
		_, _ = fmt.Fprintln(log, "skeleton:", err) // The code says it too.
		return notRun
	}
	return holds
}

func needed(values ...string) error {
	for _, value := range values {
		if value == "" {
			return errors.New("a flag of this verb is missing: run it with no verb to read them all")
		}
	}
	return nil
}

// read judges the lines of a cell, and shows them to a person.
func read(from, summary string, out, log io.Writer) int {
	lines, err := result.Read[result.Line](filepath.Join(from, trial.ResultFile))
	if err != nil {
		_, _ = fmt.Fprintln(log, "skeleton:", err) // The code says it too.
		return notRun
	}
	asked := result.All()
	verdict := result.Judge(asked, lines)
	text := result.Table(asked, lines) + "\n" + verdict.String() + "\n"
	if _, err := io.WriteString(out, text); err != nil {
		return notRun
	}
	if summary != "" {
		if err := appendTo(summary, text); err != nil {
			_, _ = fmt.Fprintln(log, "skeleton:", err) // The code says it too.
			return notRun
		}
	}
	switch {
	case verdict.Passes():
		return holds
	case verdict.Partial:
		return notJudged
	}
	return fails
}

func appendTo(path, text string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	_, err = io.WriteString(file, text)
	return errors.Join(err, file.Close())
}

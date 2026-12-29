// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command runpool-helper is what Runpool puts beside a job: as PID 1 of its capsule, as
// that of its gateway, and as what gives the gateway another policy. It is also what tries, in
// the place of a job, whether one is kept in and whether its Docker works. It links nothing but the
// standard library.
package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/rhobuild/runpool/v2/internal/gateway"
	"github.com/rhobuild/runpool/v2/internal/helper"
	"github.com/rhobuild/runpool/v2/internal/isolation/probe"
)

const usage = "usage: runpool-helper capsule | gateway | policy | probe | " + helper.TryService + " | " + helper.TryClient + " | " + helper.TryBuild

func main() {
	os.Exit(run(strings.Join(os.Args[1:], " ")))
}

// life is what one word starts, from its order, its policy or its plan to its exit code.
type life interface {
	Run(ctx context.Context) int
	Refuse(why error) int
}

func run(word string) int {
	capsule := helper.NewCapsule(os.Stdin, os.Stdout, os.Stderr)
	asked, known := map[string]life{
		"capsule": capsule,
		"gateway": gateway.New(os.Stdin, os.Stdout, os.Stderr),
		"policy":  gateway.NewRenewal(os.Stdin, os.Stderr),
		"probe":   probe.New(os.Stdin, os.Stdout, os.Stderr),

		helper.TryService: helper.NewService(os.Stderr),
		helper.TryClient:  helper.NewClient(os.Stderr),
		helper.TryBuild:   helper.NewBuild(os.Stderr),
	}[word]
	if !known {
		asked = capsule
	}
	if err := helper.WithoutEnvironment(); err != nil {
		return asked.Refuse(err)
	}
	if !known {
		return asked.Refuse(errors.New(usage))
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT) //nolint:forbidigo // the first context of the program
	defer stop()
	return asked.Run(ctx)
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command runpool-helper is what Runpool puts beside a job, as PID 1 of its
// capsule. It links nothing but the standard library.
package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/rhobuild/runpool/v2/internal/helper"
)

func main() {
	os.Exit(run(os.Args[1:], syscall.Exec, helper.NewCapsule(os.Stdin, os.Stdout, os.Stderr)))
}

// life is a helper.Capsule, or another one in a test.
type life interface {
	Run(ctx context.Context) int
	Refuse(why error) int
}

func run(arguments []string, again func(program string, arguments, environment []string) error, capsule life) int {
	if err := helper.WithoutEnvironment(os.Environ(), again); err != nil {
		return capsule.Refuse(err)
	}
	if !slices.Equal(arguments, []string{"capsule"}) {
		return capsule.Refuse(errors.New("usage: runpool-helper capsule"))
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT) //nolint:forbidigo // the first context of the program
	defer stop()
	return capsule.Run(ctx)
}

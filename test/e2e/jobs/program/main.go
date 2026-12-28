// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command program is the controller for the test beside it, in the container that an operator
// would give it. `runpool serve` lacks the check of what holds a job in, with no check a machine
// takes no job, and no setting passes over it. So this program gives a check that finds nothing.
// It has no use once `runpool serve` makes the check by itself.
//
// It serves with a configuration and the folder of a state. With that folder alone it tells what
// the state holds, which belongs to the user of the container and not to the one of the test.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/state"
)

func main() {
	do, ctx := tell, context.Background() //nolint:forbidigo // the first context of the program
	if len(os.Args) == 3 {
		do = serve
	}
	if err := do(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func serve(ctx context.Context, args []string) error {
	asked, enough := signal.NotifyContext(ctx, syscall.SIGTERM)
	defer enough()
	file, dir := args[0], args[1]
	f, err := config.Load(file, dir, runtime.GOARCH, os.Environ())
	if err != nil {
		return err
	}
	parts, err := controller.From(ctx, f, dir, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		return err
	}
	parts.Files = f.ReadFiles(file)
	parts.Check = func(context.Context) error { return nil }
	return controller.Run(ctx, asked.Done(), parts)
}

// tell writes what the test reads as its type seen.
func tell(ctx context.Context, args []string) error {
	store, err := state.OpenReadOnly(ctx, args[0])
	if err != nil {
		return err
	}
	defer store.Close()
	all := map[string]any{"Instance": store.Instance()}
	if err := store.View(ctx, func(v *state.View) error {
		var unread [4]error
		all["Host"], unread[0] = v.Host()
		all["ScaleSets"], unread[1] = v.ScaleSets()
		all["Runners"], unread[2] = v.Runners()
		all["Images"], unread[3] = v.Images()
		return errors.Join(unread[:]...)
	}); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(all)
}

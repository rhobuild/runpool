// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command guest is the program in the containers of the suite, where an engine
// runs them. It does what the fake one runs as a function.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/rhobuild/runpool/v2/internal/engine/docker"
	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
)

func main() {
	asked, stop := make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(asked, syscall.SIGTERM)
	go func() {
		<-asked
		close(stop)
	}()
	// Nothing in the container ends this context: one that refuses to end is there
	// until the engine kills it.
	ctx := context.Background() //nolint:forbidigo // the first context of the program
	if slices.Equal(os.Args[1:], []string{"finds itself"}) {
		if err := findItself(ctx); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(enginetest.Guest(ctx, enginetest.Process{
		Arguments: os.Args[1:], In: os.Stdin, Out: os.Stdout, Errors: os.Stderr, Files: os.DirFS("/"), Stop: stop,
	}))
}

// findItself is what a controller does first: it asks the Docker that runs it which
// container it is in.
func findItself(ctx context.Context) error {
	e, err := docker.NewEngine(ctx)
	if err != nil {
		return err
	}
	defer e.Close()
	self, err := e.Self(ctx)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(self)
}

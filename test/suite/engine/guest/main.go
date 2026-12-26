// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command guest is the program in the containers of the suite, where an engine
// runs them. It does what the fake one runs as a function.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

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
	os.Exit(enginetest.Guest(context.Background(), enginetest.Process{ //nolint:forbidigo // the first context of the program
		Arguments: os.Args[1:], In: os.Stdin, Out: os.Stdout, Errors: os.Stderr, Files: os.DirFS("/"), Stop: stop,
	}))
}

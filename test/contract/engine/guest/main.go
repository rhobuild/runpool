// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command guest is the program in the containers of the suite, where an engine
// runs them. It does what the fake one runs as a function.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/rhobuild/runpool/v2/internal/controller"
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
	var err error
	switch args := os.Args[1:]; {
	case slices.Equal(args, []string{"finds itself"}):
		err = findItself(ctx)
	case len(args) == 2 && args[0] == "opens a state":
		err = openState(ctx, args[1], stop)
	case len(args) == 3 && args[0] == "copies a state":
		err = os.CopyFS(args[2], os.DirFS(args[1]))
	default:
		os.Exit(enginetest.Guest(ctx, enginetest.Process{
			Arguments: args, In: os.Stdin, Out: os.Stdout, Errors: os.Stderr, Files: os.DirFS("/"), Stop: stop,
			Container: first{},
		}))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// openState is a controller that has the state of a folder until it is asked to end, and
// says of which instance it is.
func openState(ctx context.Context, dir string, stop <-chan struct{}) error {
	e, err := docker.NewEngine(ctx)
	if err != nil {
		return err
	}
	defer e.Close()
	store, err := controller.OpenState(ctx, dir, e, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		return err
	}
	fmt.Println(store.Instance())
	<-stop
	return store.Close()
}

// first writes to the output of the first program of the container, whichever this one is.
type first struct{}

func (first) Write(p []byte) (int, error) {
	out, err := os.OpenFile("/proc/1/fd/1", os.O_WRONLY, 0)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	return out.Write(p)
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

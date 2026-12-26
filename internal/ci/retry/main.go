// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Command retry repeats a command that a service outside may refuse.
//
//	go tool retry docker pull IMAGE
//
// It is for a download, and for a push that leaves the same whether it is done
// once or twice. The package again has how many times and when, and why nothing
// else is repeated.
//
// The command gets no input, since only the first try could read it. Its output
// goes where the one of this program goes, so what a try that failed wrote
// comes before what the good one writes.
//
// It ends with the code of the last try, as a shell gives it, with 127 when the
// command did not start, and with 2 when it was given none. go run turns each
// of them into 1, and go tool keeps them.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"

	"github.com/rhobuild/runpool/v2/check/again"
)

func main() {
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	os.Exit(run(context.Background(), os.Args[1:], signals, os.Stdout, os.Stderr)) //nolint:forbidigo // the first context of the program
}

func run(ctx context.Context, args []string, signals <-chan os.Signal, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "usage: go tool retry COMMAND [ARGUMENT...]")
		return 2
	}
	say := func(what string) { _, _ = fmt.Fprintf(stderr, "retry: %s: %s\n", what, strings.Join(args, " ")) }
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	started := make(chan *os.Process)
	defer close(started)
	go pass(signals, started, stop)
	code := 0
	err := again.Do(ctx, say, func(context.Context) error {
		command := exec.Command(args[0], args[1:]...) //nolint:noctx // it ends by the signals that it gets, and a context would kill it
		command.Stdout, command.Stderr = stdout, stderr
		if err := command.Start(); err != nil {
			code = 127
			stop(err) // another try would not start either
			return err
		}
		started <- command.Process
		err := command.Wait()
		code = ended(command.ProcessState)
		return err
	})
	if err != nil {
		say(err.Error())
		return max(code, 1)
	}
	return 0
}

// pass gives each signal to the command that runs, and after the first one
// nothing is tried again. A command that began as the signal came gets it too.
func pass(signals <-chan os.Signal, started <-chan *os.Process, stop context.CancelCauseFunc) {
	var running *os.Process
	var last os.Signal
	for {
		select {
		case process, more := <-started:
			if !more {
				return
			}
			running = process
		case last = <-signals:
			stop(fmt.Errorf("it was told to end: %s", last))
		}
		if running != nil && last != nil {
			_ = running.Signal(last) //nolint:errcheck // it may have ended, and how it did is what the try gives
		}
	}
}

// ended gives the code of a command as a shell does: one that a signal ended
// has 128 and the number of the signal.
func ended(state *os.ProcessState) int {
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal())
	}
	return state.ExitCode()
}

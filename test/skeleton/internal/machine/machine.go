// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package machine is what the trial does to the machine that it runs on: it
// installs an engine, reads the state of the network, and takes the engine
// away in the middle of a job. It works on a throwaway machine of GitHub's
// and nowhere else.
package machine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/tools/again"
)

// Machine runs the programs of the machine and shows what they say.
type Machine struct {
	Log io.Writer
}

// Allowed refuses every machine that is not thrown away after the trial.
func Allowed(variable func(string) string) error {
	if variable("GITHUB_ACTIONS") != "true" || variable("RUNNER_ENVIRONMENT") != "github-hosted" {
		return errors.New("the trial changes the engine of its machine, so it runs on a machine that GitHub hosts and throws away, and on no other")
	}
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return errors.New("the trial runs on Linux as root: it installs an engine and reads the firewall")
	}
	return nil
}

// Do runs a program that has to end with 0, and gives its standard output.
func (m Machine) Do(ctx context.Context, name string, arguments ...string) (string, error) {
	return m.run(ctx, os.Environ(), name, arguments...)
}

func (m Machine) run(ctx context.Context, environment []string, name string, arguments ...string) (string, error) {
	whole := name + " " + strings.Join(arguments, " ")
	_, _ = fmt.Fprintln(m.Log, "$", whole) // The log is for people alone.
	command := exec.CommandContext(ctx, name, arguments...)
	command.Env = environment
	var out, wrong bytes.Buffer
	command.Stdout, command.Stderr = &out, io.MultiWriter(&wrong, m.Log)
	if err := command.Run(); err != nil {
		text := strings.TrimSpace(wrong.String())
		return out.String(), fmt.Errorf("%s: %w: %s", whole, err, text[max(0, len(text)-600):])
	}
	return out.String(), nil
}

// Docker runs one docker command. A pull is tried again: a registry that is away
// for a moment says nothing of what the trial asks. Nothing else is, since what
// failed for a fault of the tree has to be seen.
func (m Machine) Docker(ctx context.Context, arguments ...string) (string, error) {
	var out string
	one := func(ctx context.Context) (err error) {
		out, err = m.Do(ctx, "docker", arguments...)
		return err
	}
	var err error
	if arguments[0] == "pull" {
		err = again.Do(ctx, m.tell, one)
	} else {
		err = one(ctx)
	}
	return strings.TrimSpace(out), err
}

// tell says why something is tried again.
func (m Machine) tell(why string) { _, _ = fmt.Fprintln(m.Log, why) } // The log is for people alone.

// Pause waits, and ends at once with an error when the trial is stopped.
func Pause(ctx context.Context, long time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(long):
		return nil
	}
}

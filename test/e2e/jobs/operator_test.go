// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package jobs_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// The labels that Compose puts on what it makes. A command has a container of its own, whose second
// label is True, and that of the controller has it False.
const (
	project = "com.docker.compose.project="
	oneOff  = "com.docker.compose.oneoff="
)

// command is what an operator types in the folder of the Compose file, in words with no space in them.
func (c *controller) command(ctx context.Context, typed string) *exec.Cmd {
	words := strings.Fields(typed)
	command := exec.CommandContext(ctx, words[0], words[1:]...)
	command.Dir = c.folder
	command.WaitDelay = 5 * time.Second // Docker starts Compose, which may outlive it and hold the output.
	return command
}

// types gives what a command answers, and with an error all that it said.
func (c *controller) types(ctx context.Context, typed string) (string, error) {
	said, err := c.command(ctx, typed).Output()
	if failed, ok := errors.AsType[*exec.ExitError](err); ok {
		err = fmt.Errorf("%s: %w:\n%s%s", typed, err, said, failed.Stderr)
	}
	return strings.TrimSpace(string(said)), err
}

// run is for a command without which the test cannot go on.
func (c *controller) run(ctx context.Context, t *testing.T, typed string) string {
	t.Helper()
	said, err := c.types(ctx, typed)
	c.must(ctx, t, err)
	return said
}

// heeds is how long a command may go on after Ctrl-C.
const heeds = 20 * time.Second

// interrupted has Ctrl-C end a command once it says something. It gives the code of its end, or -1 when it went
// on, and why the signal did not reach it, if it did not.
func (c *controller) interrupted(ctx context.Context, t *testing.T, typed, once string) (code int, missed error) {
	t.Helper()
	running, enough := context.WithCancel(ctx)
	defer enough()
	command := c.command(running, typed)
	var said, beside strings.Builder
	command.Stderr = &beside
	answers, err := command.StdoutPipe()
	c.must(ctx, t, errors.Join(err, command.Start()))
	heard := false
	for lines := bufio.NewScanner(answers); lines.Scan(); {
		said.WriteString(lines.Text() + "\n")
		if !heard && strings.HasPrefix(lines.Text(), once) {
			heard, missed = true, c.signals(ctx)
			defer time.AfterFunc(heeds, enough).Stop()
		}
	}
	err = command.Wait()
	t.Log(c.place.Public(said.String() + beside.String()))
	if _, ended := errors.AsType[*exec.ExitError](err); ctx.Err() != nil || err != nil && !ended {
		c.must(ctx, t, err)
	}
	if !heard {
		t.Errorf("it never said %q", once)
	}
	return command.ProcessState.ExitCode(), missed
}

// signals is Ctrl-C for the command that has a container of its own. Compose would hand it on from a terminal,
// and there is none here.
func (c *controller) signals(ctx context.Context) error {
	id, err := c.types(ctx, "docker ps --quiet --filter=label="+project+c.mark+" --filter=label="+oneOff+"True")
	if err == nil && id == "" {
		err = errors.New("its container had left")
	}
	if err == nil {
		_, err = c.types(ctx, "docker kill --signal=INT "+id)
	}
	return err
}

// composed are the containers, the networks and the volumes that Compose has of this run.
func (c *controller) composed(ctx context.Context) (left []string, err error) {
	for _, list := range []string{"docker ps --all", "docker network ls", "docker volume ls"} {
		said, unlisted := c.types(ctx, list+" --quiet --filter=label="+project+c.mark)
		left, err = append(left, strings.Fields(said)...), errors.Join(err, unlisted)
	}
	return left, err
}

// images are all that Docker has here, also those with no name, as one that Runpool pulls by its digest.
func (c *controller) images(ctx context.Context, t *testing.T) []string {
	t.Helper()
	return slices.Sorted(strings.FieldsSeq(c.run(ctx, t, "docker image ls --all --quiet --no-trunc")))
}

// shown is a part of the status as an operator reads it.
func shown(part any) string {
	text, err := json.Marshal(part)
	if err != nil {
		return err.Error()
	}
	return string(text)
}

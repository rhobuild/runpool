// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/tools/again"
)

// tagOf is the name that an image has on the computer that judged it.
func tagOf(name string) string { return "runpool-check:" + name }

// anyPlatform is what docker runs with: the platform that a person set for other
// work would give an image that holds the program of another machine.
var anyPlatform = []string{"DOCKER_DEFAULT_PLATFORM="}

// from is a line that names the base of a stage: its platform when the line has one, the
// base, and the name of the stage. On Windows, Git may end the line with a return too.
var from = regexp.MustCompile(`(?m)^FROM (--platform=\S+ )?(\S+)(?: AS (\S+))?\r?$`)

// engine gives the platform of the engine that answers here, or why none does.
func (t *tree) engine(ctx context.Context) (platform, none string, err error) {
	o, err := t.start(ctx, t.root, anyPlatform, "docker", "version", "--format", "{{.Server.Os}}/{{.Server.Arch}}")
	said := strings.TrimSpace(o.stdout)
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return "", "this computer has no docker", nil
	case err != nil:
		return "", "", err
	case o.code != 0:
		return "", "no engine of Docker answers: " + o.said(), nil
	case !strings.HasPrefix(said, "linux/"):
		return "", "the engine of Docker is of " + said + " and not of Linux", nil
	}
	return said, "", nil
}

// pull brings an image with more than one try, since what then uses it has one: a
// build can fail for a fault of the tree.
func (t *tree) pull(ctx context.Context, image string, flags ...string) error {
	order := slices.Concat([]string{"pull", "--quiet"}, flags, []string{image})
	return again.Do(ctx, func(string) {}, func(ctx context.Context) error {
		_, err := t.run(ctx, anyPlatform, "docker", order...)
		return err
	})
}

// pullBases brings each image that a stage of a Dockerfile begins from. A stage may also
// begin from an earlier one, which is in no registry. An image that two stages have comes
// once, for the platform of the first: the store overlay2 refuses a digest that it has for
// another platform. The build then brings what the second needs.
func (t *tree) pullBases(ctx context.Context, file string) error {
	text, err := os.ReadFile(t.path(file))
	if err != nil {
		return err
	}
	lines := from.FindAllStringSubmatch(string(text), -1)
	if lines == nil {
		return fmt.Errorf("%s names no base", file)
	}
	var known []string
	for _, line := range lines {
		platform, base, stage := strings.Fields(line[1]), line[2], line[3]
		if !slices.Contains(known, base) {
			if err := t.pull(ctx, base, platform...); err != nil {
				return err
			}
		}
		known = append(known, stage, base)
	}
	return nil
}

// inside starts a container that Docker removes when its program ends, with no
// network. It gives the code of the program, and an error for the 125 by which Docker
// says that it started none.
func (t *tree) inside(ctx context.Context, args ...string) (output, error) {
	name := "runpool-check-" + strings.ToLower(rand.Text())
	o, err := t.start(ctx, t.root, anyPlatform, "docker",
		append([]string{"run", "--rm", "--pull", "never", "--network", "none", "--name", name}, args...)...)
	if err == nil && o.code == 125 {
		err = fmt.Errorf("docker run ended with 125: %s", o.said())
	}
	if ctx.Err() != nil {
		// The end of docker run is not the end of its container. It may have been
		// made and not started, and docker kill would refuse that one.
		last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second) //nolint:forbidigo // the call is over and the container is not
		defer cancel()
		_, removed := t.run(last, anyPlatform, "docker", "rm", "--force", "--volumes", name)
		err = errors.Join(err, removed)
	}
	return o, err
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

const (
	// tried is the image of a try, and its network.
	tried = "runpool-try"
	// triedHelper is where that image has this program, which is all that it has.
	triedHelper = "/helper"
	// triedMemory is the limit of the container that looks for the other one.
	triedMemory = 64 << 20
)

// try does what the steps of a job do with Docker, by their user and with their variables: it makes
// an image, starts two containers on a network, of which one has a limit and finds the other by its
// name, and builds an image. The first that it cannot is the reason. It pulls nothing, so that a
// registry that is away says nothing against the image or the profile of the job.
func (c Capsule) try(ctx context.Context, b booted) error {
	ctx, cancel := context.WithTimeoutCause(ctx, protocol.TryTime, had(protocol.TryTime))
	defer cancel()
	image, err := imageOf(c.at.helper)
	if err != nil {
		return fmt.Errorf("the image of a try: %w", err)
	}
	recipe := fmt.Sprintf("FROM %s\nRUN [%q, %q]\n", tried, triedHelper, TryBuild)
	for _, step := range []struct {
		cannot string
		in     io.Reader
		asks   []string
	}{
		{"make an image", image, []string{"import", "-", tried}},
		{"make a network", nil, []string{"network", "create", tried}},
		{"start a container", nil, []string{"run", "--detach", "--name", serviceName, "--network", tried, tried, triedHelper, TryService}},
		{"use a container beside another", nil, []string{"run", "--rm", "--network", tried, "--memory", strconv.Itoa(triedMemory), tried, triedHelper, TryClient}},
		{"build an image", strings.NewReader(recipe), []string{"build", "--quiet", "-"}}, // It says its error alone.
	} {
		if err := c.docker(ctx, b, step.in, step.asks); err != nil {
			return fmt.Errorf("a job cannot %s: %w", step.cannot, err)
		}
	}
	return nil
}

// docker runs the client of Docker that a step of the job would find. A client that fails does not know
// whether its Docker has ended, so that is asked first.
func (c Capsule) docker(ctx context.Context, b booted, in io.Reader, asks []string) error {
	client, there := find("docker", imagePath(b.order.AllVariables()))
	if !there {
		return errors.New("there is no docker on its path")
	}
	var said last
	command := asRunner(ctx, b.order, b.id, &said, client, asks...)
	command.Stdin = in
	// What is tried is the Docker of the job, which alone has the image of the try. A builder that a
	// variable names may be elsewhere, or be made by a step of the job. A client before Docker 29 may be
	// told to take signed images alone.
	command.Env = append(command.Env, "BUILDX_BUILDER=default", "DOCKER_CONTENT_TRUST=0")
	err := c.at.run(command)
	if err == nil || errors.Is(err, exec.ErrWaitDelay) { // It ended well, and a program that it left holds the pipe.
		return nil
	}
	if ctx.Err() != nil {
		err = context.Cause(ctx)
	} else if gone := b.docker.answers(ctx, c.at.socket); gone != nil {
		return gone
	}
	return said.why("docker "+asks[0], err)
}

// imageOf packs a program alone, as `docker import` takes an image.
func imageOf(program string) (io.Reader, error) {
	text, err := os.ReadFile(program)
	if err != nil {
		return nil, err
	}
	var image bytes.Buffer
	pack := tar.NewWriter(&image)
	if err := pack.WriteHeader(&tar.Header{Name: strings.TrimPrefix(triedHelper, "/"), Mode: 0o755, Size: int64(len(text))}); err != nil {
		return nil, err
	}
	_, err = pack.Write(text)
	return &image, errors.Join(err, pack.Close())
}

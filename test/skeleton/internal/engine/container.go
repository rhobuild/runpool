// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"
)

// Spec is what a container is made of. All that is of Runpool has labels,
// so that it is found again after a restart.
type Spec struct {
	Name       string
	Image      string
	Labels     map[string]string
	Entrypoint []string
	Arguments  []string
	Network    string
	// Input opens the standard input for one line.
	Input bool
	// Volumes are the names of volumes by the folder where they stand. A
	// name that is empty asks for a volume that goes with the container.
	Volumes map[string]string
	// AsRoot is the form of a capsule with no wall: it is as strong as root
	// on the machine. The others have the capabilities named and no more.
	AsRoot       bool
	Capabilities []string
	ReadOnly     bool
	Settings     map[string]string
	Memory       int64
	Processes    int64
}

// Create makes a container and does not start it.
func (e *Engine) Create(ctx context.Context, s Spec) (string, error) {
	host := &container.HostConfig{
		NetworkMode:    container.NetworkMode(s.Network),
		Privileged:     s.AsRoot,
		CapAdd:         s.Capabilities,
		ReadonlyRootfs: s.ReadOnly,
		Sysctls:        s.Settings,
		LogConfig:      container.LogConfig{Type: "json-file", Config: map[string]string{"max-size": "16m", "max-file": "2"}},
		Resources:      container.Resources{Memory: s.Memory, MemorySwap: s.Memory},
	}
	if !s.AsRoot {
		host.CapDrop = []string{"ALL"}
		host.SecurityOpt = []string{"no-new-privileges"}
	}
	if s.Processes > 0 {
		host.PidsLimit = &s.Processes
	}
	for folder, volume := range s.Volumes {
		host.Mounts = append(host.Mounts, mount.Mount{Type: mount.TypeVolume, Source: volume, Target: folder})
	}
	made, err := e.client.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:       s.Name,
		HostConfig: host,
		Config: &container.Config{
			Image: s.Image, Labels: s.Labels, Entrypoint: s.Entrypoint, Cmd: s.Arguments,
			User: "0:0", WorkingDir: "/", OpenStdin: s.Input, StdinOnce: s.Input,
		},
	})
	if err != nil {
		return "", fmt.Errorf("make the container %s: %w", s.Name, err)
	}
	return made.ID, nil
}

// Copy puts a plain tar into a container that was made and did not start.
func (e *Engine) Copy(ctx context.Context, id string, tar io.Reader) error {
	_, err := e.client.CopyToContainer(ctx, id, client.CopyToContainerOptions{
		DestinationPath: "/", Content: tar, CopyUIDGID: true,
	})
	return err
}

// Start starts a container.
func (e *Engine) Start(ctx context.Context, id string) error {
	_, err := e.client.ContainerStart(ctx, id, client.ContainerStartOptions{})
	return err
}

// inputTime is how long the engine has to take one line of input.
const inputTime = 10 * time.Second

// Input gives a container its one line and closes its input. The engine says
// nothing when it has given the line on: it holds the connection until the
// container ends. That the line arrived is for the container to say.
func (e *Engine) Input(ctx context.Context, id, line string) error {
	attached, err := e.client.ContainerAttach(ctx, id, client.ContainerAttachOptions{Stream: true, Stdin: true})
	if err != nil {
		return err
	}
	defer attached.Close()
	if err := attached.Conn.SetDeadline(time.Now().Add(inputTime)); err != nil {
		return err
	}
	if _, err := io.WriteString(attached.Conn, line+"\n"); err != nil {
		return err
	}
	return attached.CloseWrite()
}

// Words follows what a container writes on standard output from a moment on,
// until it ends. Its standard error is never asked for.
func (e *Engine) Words(ctx context.Context, id string, since time.Time, to io.Writer) error {
	log, err := e.client.ContainerLogs(ctx, id, client.ContainerLogsOptions{
		ShowStdout: true, Follow: true, Since: since.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return err
	}
	defer func() { _ = log.Close() }() // It was read to its end or is not wanted.
	_, err = stdcopy.StdCopy(to, io.Discard, log)
	return err
}

// Wait gives the exit code of a container when it ends. An engine that goes
// away is an error, and says nothing about the container.
func (e *Engine) Wait(ctx context.Context, id string) (int, error) {
	waiting := e.client.ContainerWait(ctx, id, client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning})
	select {
	case err := <-waiting.Error:
		return 0, err
	case ended := <-waiting.Result:
		if ended.Error != nil {
			return 0, errors.New(ended.Error.Message)
		}
		return int(ended.StatusCode), nil
	}
}

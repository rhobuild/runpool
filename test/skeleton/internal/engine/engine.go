// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package engine is the one place that knows which engine runs the
// containers: Docker. What stands above it asks for a closed network, a
// container and a line of input, and never names a driver.
package engine

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// Engine speaks with the engine of this machine.
type Engine struct {
	client *client.Client
}

// New connects to the engine and asks for its version, so that one that
// cannot be spoken to is known at once.
func New(ctx context.Context) (*Engine, error) {
	c, err := client.New(client.FromEnv)
	if err != nil {
		return nil, err
	}
	if _, err := c.Ping(ctx, client.PingOptions{NegotiateAPIVersion: true}); err != nil {
		_ = c.Close() // Nothing was asked of it.
		return nil, fmt.Errorf("the engine does not answer: %w", err)
	}
	return &Engine{client: c}, nil
}

// Close ends the connection.
func (e *Engine) Close() error { return e.client.Close() }

// Answers asks for a sign of life.
func (e *Engine) Answers(ctx context.Context) error {
	_, err := e.client.Ping(ctx, client.PingOptions{})
	return err
}

// Gone says whether an error means that what was asked for does not exist.
func Gone(err error) bool { return errdefs.IsNotFound(err) }

// Image is what a container needs to know of the image it is made from.
type Image struct {
	Architecture string
	User         string
	Folder       string
	Variables    []string
}

// Image reads an image that this machine has.
func (e *Engine) Image(ctx context.Context, name string) (Image, error) {
	found, err := e.client.ImageInspect(ctx, name)
	if err != nil {
		return Image{}, err
	}
	image := Image{Architecture: found.Architecture}
	if found.Config != nil {
		image.User = found.Config.User
		image.Folder = found.Config.WorkingDir
		image.Variables = found.Config.Env
	}
	return image, nil
}

// Container is what is known of one container.
type Container struct {
	ID      string
	Image   string
	Labels  map[string]string
	Running bool
	// Code is how it ended, once it does not run.
	Code int
	// Networks are its addresses by the name of the network.
	Networks map[string]netip.Prefix
}

// Container reads a container by its name or its ID.
func (e *Engine) Container(ctx context.Context, name string) (Container, error) {
	found, err := e.client.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if err != nil {
		return Container{}, err
	}
	return read(found.Container), nil
}

func read(found container.InspectResponse) Container {
	one := Container{ID: found.ID, Image: found.Image, Networks: make(map[string]netip.Prefix)}
	if found.Config != nil {
		one.Labels = found.Config.Labels
	}
	if found.State != nil {
		one.Running = found.State.Running
		one.Code = found.State.ExitCode
	}
	if found.NetworkSettings != nil {
		for name, network := range found.NetworkSettings.Networks {
			if network != nil && network.IPAddress.IsValid() {
				one.Networks[name] = netip.PrefixFrom(network.IPAddress, network.IPPrefixLen)
			}
		}
	}
	return one
}

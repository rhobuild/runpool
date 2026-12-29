// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package docker reaches the Docker of this machine.
package docker

import (
	"context"
	"fmt"

	"github.com/moby/moby/client"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// Engine is Docker behind the port of package engine.
type Engine struct {
	cli    *client.Client
	mounts string // the file in which the kernel says what is mounted for this program
}

var _ engine.Engine = (*Engine)(nil)

// NewEngine connects to the Docker of this machine, and gives an error if it does
// not answer or if this program does not speak its API.
func NewEngine(ctx context.Context) (*Engine, error) {
	cli, err := connect(ctx)
	if err != nil {
		return nil, ofDocker(ctx, err)
	}
	return &Engine{cli: cli, mounts: "/proc/self/mountinfo"}, nil
}

func (e *Engine) Close() error { return e.cli.Close() }

// connect asks twice, so that a Docker that is not there is told apart from one
// whose API is of no use here. Left to the first real question, the second would
// come to light as whatever that question fails with.
func connect(ctx context.Context) (*client.Client, error) {
	cli, err := client.New(client.FromEnv)
	if err != nil {
		return nil, err
	}
	if _, err := cli.Ping(ctx, client.PingOptions{}); err != nil {
		cli.Close()
		return nil, fmt.Errorf("docker daemon unreachable: %w", err)
	}
	if _, err := cli.Ping(ctx, client.PingOptions{NegotiateAPIVersion: true}); err != nil {
		cli.Close()
		return nil, fmt.Errorf("docker daemon answered but its API version is unusable: %w", err)
	}
	return cli, nil
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The words by which a try starts this program in the containers of its Docker.
const (
	TryService = "try-service"
	TryClient  = "try-client"
	TryBuild   = "try-build"
)

const (
	// serviceName is the container that the other one looks for, and servicePort where it listens.
	serviceName, servicePort = "service", "8080"
	// reachTime is how long a container has to reach the other. That one may still be starting.
	reachTime = 30 * time.Second
)

// Step is what one container of a try does.
type Step struct {
	do  func(ctx context.Context) error
	log io.Writer
}

// NewService gives the container that the other one looks for.
func NewService(log io.Writer) Step {
	return Step{log: log, do: func(ctx context.Context) error {
		listener, err := new(net.ListenConfig).Listen(ctx, "tcp", ":"+servicePort)
		if err != nil {
			return err
		}
		<-ctx.Done() // The kernel takes each call by itself.
		return listener.Close()
	}}
}

// NewClient gives the container that has a limit and looks for the other.
func NewClient(log io.Writer) Step {
	return client(log, "/", net.JoinHostPort(serviceName, servicePort))
}

// client is NewClient with the folder where the files of its container begin and the place of the other.
func client(log io.Writer, root, to string) Step {
	return Step{log: log, do: func(ctx context.Context) error {
		if err := limited(root, triedMemory); err != nil {
			return err
		}
		return reach(ctx, to)
	}}
}

// NewBuild gives a step of a build. That it runs is all that it has to show.
func NewBuild(log io.Writer) Step {
	return Step{log: log, do: func(context.Context) error { return nil }}
}

// Run does the step, and gives the exit code of its container.
func (s Step) Run(ctx context.Context) int {
	if err := s.do(ctx); err != nil {
		return s.Refuse(err)
	}
	return 0
}

// Refuse says what went wrong. Docker gives it to whoever started the container.
func (s Step) Refuse(why error) int {
	fmt.Fprintln(s.log, why)
	return 1
}

// limited asks the kernel for the limit of memory of this container, since Docker starts one without
// it where it cannot give it, and only warns. root is where the files of the container begin. Its
// cgroup is the root of those that it sees, unless its Docker shows it all of them.
func limited(root string, memory int) error {
	own, err := os.ReadFile(filepath.Join(root, "proc/self/cgroup"))
	if err != nil {
		return err
	}
	group := strings.TrimPrefix(strings.TrimSpace(string(own)), "0::")
	limit, err := os.ReadFile(filepath.Join(root, "sys/fs/cgroup", group, "memory.max"))
	if err != nil {
		return err
	}
	if got := strings.TrimSpace(string(limit)); got != strconv.Itoa(memory) {
		return fmt.Errorf("a container that was given %d bytes of memory at most has the limit %q", memory, got)
	}
	return nil
}

// reach calls another container until it answers. What the last call met is the reason.
func reach(ctx context.Context, to string) error {
	ctx, cancel := context.WithTimeout(ctx, reachTime)
	defer cancel()
	again := time.NewTicker(100 * time.Millisecond)
	defer again.Stop()
	var why error
	for {
		connection, err := new(net.Dialer).DialContext(ctx, "tcp", to)
		if err == nil {
			return connection.Close()
		}
		if why == nil || ctx.Err() == nil {
			why = err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("it does not reach the container %s in %v: %w", serviceName, reachTime, why)
		case <-again.C:
		}
	}
}

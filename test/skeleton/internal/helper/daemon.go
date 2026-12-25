// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/order"
)

// Socket is where the Docker inside listens, which is where the runner and
// every tool of a job look for it.
const Socket = "/var/run/docker.sock"

// daemonTime is how long the Docker inside has to answer.
const daemonTime = 2 * time.Minute

// startDaemon starts Docker with no option of ours: what an operator writes
// in its own file is what holds. It gives back a channel that hears its end.
func (c Capsule) startDaemon(ctx context.Context, o order.Order) (*exec.Cmd, <-chan error, error) {
	path := dockerPath(o.Variables)
	program, ok := find("dockerd", path)
	if !ok {
		return nil, nil, errors.New("the image has no dockerd")
	}
	daemon := exec.CommandContext(ctx, program)
	daemon.Env = append(append([]string(nil), o.Variables...), "PATH="+path)
	daemon.Stdout, daemon.Stderr = c.Log, c.Log
	if err := daemon.Start(); err != nil {
		return nil, nil, err
	}
	ended := make(chan error, 1)
	go func() { ended <- daemon.Wait() }()
	return daemon, ended, nil
}

// answers waits until Docker answers on its socket, or ends, or has no time
// left.
func answers(ctx context.Context, socket string, ended <-chan error) error {
	ctx, cancel := context.WithTimeout(ctx, daemonTime)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", socket)
		},
	}}
	defer client.CloseIdleConnections()
	look := time.NewTicker(100 * time.Millisecond)
	defer look.Stop()
	for {
		if ping(ctx, client) == nil {
			return nil
		}
		select {
		case err := <-ended:
			return fmt.Errorf("it ended before it answered: %w", errors.Join(err, errors.New("see its log")))
		case <-ctx.Done():
			return fmt.Errorf("it did not answer: %w", ctx.Err())
		case <-look.C:
		}
	}
}

func ping(ctx context.Context, client *http.Client) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/_ping", nil)
	if err != nil {
		return err
	}
	answer, err := client.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = answer.Body.Close() }() // Its code is all that is asked.
	if answer.StatusCode != http.StatusOK {
		return errors.New(answer.Status)
	}
	return nil
}

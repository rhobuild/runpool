// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package helper is PID 1 of a capsule. It makes the inside of the container
// ready for a Docker of its own, starts it, waits for the credential of one
// run and gives it to the runner. It links nothing but the standard library,
// because it runs beside steps that nobody trusts.
package helper

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/order"
)

// Capsule is what the helper speaks through.
type Capsule struct {
	// In brings the credential, Words takes the lines for the controller,
	// and Log all the rest.
	In    io.Reader
	Words io.Writer
	Log   io.Writer
}

// Run does the whole life of a capsule and gives its exit code.
func (c Capsule) Run(ctx context.Context) int {
	stop := stops()
	code, err := c.run(ctx, stop)
	if err != nil {
		c.log("%v", err)
	}
	return code
}

func (c Capsule) run(ctx context.Context, stop <-chan os.Signal) (int, error) {
	text, err := os.ReadFile(order.Path)
	if err != nil {
		return order.NoRunner, err
	}
	o, err := order.Decode(text)
	if err != nil {
		return order.NoRunner, err
	}
	if names := lacking(o); len(names) > 0 {
		return order.NoRunner, order.Say(c.Words, order.Word{Word: order.Lacks, Names: names})
	}
	id, err := lookUp(o.User)
	if err != nil {
		return order.NoRunner, err
	}
	if err := prepare(o, id); err != nil {
		return order.NoRunner, err
	}
	daemon, ended, err := c.startDaemon(ctx, o)
	if err != nil {
		return order.NoRunner, fmt.Errorf("start Docker: %w", err)
	}
	if err := answers(ctx, Socket, ended); err != nil {
		return order.NoRunner, fmt.Errorf("start Docker: %w", err)
	}
	known, err := version(ctx, o, id)
	if err != nil {
		return order.NoRunner, err
	}
	if err := order.Say(c.Words, order.Word{Word: order.Ready, Runner: known}); err != nil {
		return order.NoRunner, err
	}
	secret, err := c.wait(ctx, o.Patience(), stop)
	if err != nil {
		return order.NoRunner, fmt.Errorf("no runner started: %w", err)
	}
	runner := c.runner(o, id, secret)
	if err := runner.Start(); err != nil {
		return order.NoRunner, fmt.Errorf("start the runner: %w", err)
	}
	return c.follow(ctx, runner, daemon, ended, stop), nil
}

// prepare is what the inside of the container needs before Docker starts.
func prepare(o order.Order, id identity) error {
	if err := Delegate("/sys/fs/cgroup"); err != nil {
		return fmt.Errorf("give the limits to the Docker inside: %w", err)
	}
	if err := Route(o.Gateway); err != nil {
		return err
	}
	if err := Resolve("/etc/resolv.conf", o.Gateway); err != nil {
		return err
	}
	if o.Cache == "" {
		return nil
	}
	// A new volume is root's, and the job is not. What a job left in it is
	// his already.
	if err := os.Chown(o.Cache, int(id.user), int(id.group)); err != nil {
		return fmt.Errorf("the folder of the cache: %w", err)
	}
	return nil
}

// wait takes the credential, for as long as the order says. A time that ends
// is what frees a capsule whose controller never came back.
func (c Capsule) wait(ctx context.Context, patience time.Duration, stop <-chan os.Signal) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	go func() {
		select {
		case <-stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	return credential(ctx, c.In)
}

// follow stays with the runner until it ends. The Docker inside is not asked
// to end: its data goes with the capsule.
func (c Capsule) follow(ctx context.Context, runner, daemon *exec.Cmd, daemonEnded <-chan error, stop <-chan os.Signal) int {
	ended := make(chan error, 1)
	go func() { ended <- runner.Wait() }()
	watching, cancel := context.WithCancel(ctx)
	defer cancel()
	watch := watcher{root: "/proc", self: os.Getpid(), own: []int{runner.Process.Pid, daemon.Process.Pid}, words: c.Words, reap: reap}
	go watch.run(watching, c.log)
	for {
		select {
		case err := <-ended:
			return exitCode(code(err))
		case err := <-daemonEnded:
			c.log("Docker ended before the job did: %v", err)
			daemonEnded = nil
		case <-stop:
			// The runner says goodbye by itself when it is asked to end.
			if err := runner.Process.Signal(terminate); err != nil {
				c.log("ask the runner to end: %v", err)
			}
		}
	}
}

// exitCode keeps the code that says "no runner started" from a runner that
// did start and ended with the same number.
func exitCode(runner int) int {
	if runner == order.NoRunner {
		return 1
	}
	return runner
}

func (c Capsule) log(format string, values ...any) {
	// There is nobody to tell when the log itself cannot be written.
	_, _ = fmt.Fprintf(c.Log, "runpool-helper: %s\n", strings.TrimSpace(fmt.Sprintf(format, values...)))
}

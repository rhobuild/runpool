// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// Capsule is one capsule, from its order to its end.
type Capsule struct {
	in    io.Reader
	words io.Writer
	log   *os.File
	at    place
}

// NewCapsule gives the capsule that this program is PID 1 of. in brings the
// credential, words takes the lines for the controller, and log all the rest. The
// log is a file, since the runner and what it leaves behind write to it by
// themselves: with any other writer its end would wait for the last of them.
func NewCapsule(in io.Reader, words io.Writer, log *os.File) Capsule {
	return Capsule{in: in, words: words, log: log, at: inside()}
}

// Run does the whole life of the capsule and gives its exit code. ctx ends when
// the capsule is told to stop.
func (c Capsule) Run(ctx context.Context) int {
	b, err := c.boot(ctx)
	if err != nil {
		return c.Refuse(err)
	}
	runner, err := c.begin(ctx, b)
	if err != nil {
		// After `ready` the controller listens for `busy` alone, and the code tells it
		// what it has to know: no job is lost.
		c.tell("no runner started: %v", err)
		return protocol.NoRunner
	}
	return c.follow(ctx, runner, b.docker, c.watcher(runner.Process.Pid, b.docker.pid))
}

// Refuse says why no runner starts, and gives the exit code for it.
func (c Capsule) Refuse(why error) int {
	c.tell("%v", why)
	word := protocol.Word{Word: protocol.Failed, Why: why.Error()}
	var names lacks
	if errors.As(why, &names) {
		word = protocol.Word{Word: protocol.Lacks, Names: names}
	}
	if err := protocol.Say(c.words, word); err != nil {
		c.tell("%v", err)
	}
	return protocol.NoRunner
}

// lacks is what the image has not and a job needs.
type lacks []string

func (l lacks) Error() string { return "the image lacks " + strings.Join(l, ", ") }

// booted is a capsule that waits for its credential.
type booted struct {
	order  protocol.Order
	id     identity
	docker *daemon
}

// boot makes the capsule ready and says so. No job is lost by an error of it,
// since the controller asks for a credential only once it heard `ready`.
func (c Capsule) boot(ctx context.Context) (b booted, err error) {
	text, err := os.ReadFile(c.at.order)
	if err != nil {
		return b, err
	}
	if b.order, err = protocol.Decode(text); err != nil {
		return b, err
	}
	ofImage := lacking(c.at.bin, b.order, b.order.Variables)
	if b.id, err = lookUp("/etc", b.order.User); err != nil {
		return b, lacks(ofImage) // The user is among them.
	}
	if err := c.at.prepare(ctx, b.order, b.id); err != nil {
		return b, err
	}
	if err := missing(lacking(c.at.bin, b.order, b.order.AllVariables()), ofImage); err != nil {
		return b, err
	}
	if b.docker, err = startDaemon(b.order, c.log); err != nil {
		return b, fmt.Errorf("start Docker: %w", err)
	}
	if err := b.docker.answers(ctx, c.at.socket); err != nil {
		return b, err
	}
	may, err := mayUse(c.at.socket, b.id)
	if err != nil {
		return b, fmt.Errorf("who may use Docker: %w", err)
	}
	if !may {
		return b, lacks{fmt.Sprintf("a group that lets the user %s use %s", b.order.User, c.at.socket)}
	}
	version, err := c.version(ctx, b)
	if err != nil {
		return b, err
	}
	if b.order.Try {
		if err := c.try(ctx, b); err != nil {
			return b, err
		}
	}
	return b, protocol.Say(c.words, protocol.Word{Word: protocol.Ready, Runner: version})
}

// versionTime is how long the runner has to say its version.
const versionTime = 30 * time.Second

func (c Capsule) version(ctx context.Context, b booted) (string, error) {
	return ask(ctx, versionTime, func(ctx context.Context, said io.Writer) error {
		return c.at.run(versionCommand(ctx, b.order, b.id, said))
	})
}

// begin waits for the credential and starts the runner with it.
func (c Capsule) begin(ctx context.Context, b booted) (*exec.Cmd, error) {
	secret, err := credential(ctx, c.in, b.order.Patience(), b.docker.done)
	if err != nil {
		return nil, err
	}
	command := runner(b.order, b.id, secret, c.log)
	return command, c.launch(ctx, b.docker, command)
}

// launch starts the runner. A stop or the fall of Docker may have come together
// with the credential, and this is the last moment at which no job is lost by it.
func (c Capsule) launch(ctx context.Context, docker *daemon, runner *exec.Cmd) error {
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-docker.done:
		return docker.why("Docker ended", docker.err)
	default:
		return c.at.start(runner)
	}
}

// watcher is the one that looks at the processes of this capsule. The two that it
// is given are those that somebody else waits for.
func (c Capsule) watcher(runner, docker int) watcher {
	return watcher{root: c.at.processes, self: os.Getpid(), own: []int{runner, docker}, words: c.words, reap: reap}
}

// follow stays with a runner that has started until it ends, and gives the exit
// code of the capsule. A stop is passed on once, and the runner then says goodbye
// by itself. Its Docker is neither asked to end nor waited for, since its data
// goes with the capsule.
func (c Capsule) follow(ctx context.Context, runner *exec.Cmd, docker *daemon, watch watcher) int {
	ended := make(chan error, 1)
	go func() { ended <- runner.Wait() }()
	done := make(chan struct{})
	var looks sync.WaitGroup
	looks.Go(func() { watch.run(done, c.tell) })
	// Each one is heard once: a channel that is closed is ready for ever.
	stop, fell := ctx.Done(), docker.done
	for {
		select {
		case how := <-ended:
			close(done)
			looks.Wait() // It may be saying a word.
			return exitCode(how)
		case <-stop:
			stop = nil
			if err := runner.Process.Signal(watch.ending()); err != nil {
				c.tell("ask the runner to end: %v", err)
			}
		case <-fell:
			fell = nil
			c.tell("%v", docker.why("Docker ended before the job did", docker.err))
		}
	}
}

// exitCode is how a process ended, as a shell tells it: a signal has 128 before
// its number. The code for "no runner started" is never the one of a runner.
func exitCode(how error) int {
	var exit *exec.ExitError
	switch {
	case how == nil:
		return 0
	case !errors.As(how, &exit) || exit.ExitCode() == protocol.NoRunner:
		return 1
	}
	if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal())
	}
	return exit.ExitCode()
}

// tell writes a line of the log. There is nobody to tell when that fails.
func (c Capsule) tell(format string, values ...any) {
	fmt.Fprintf(c.log, "runpool-helper: "+format+"\n", values...)
}

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package trial

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/machine"
)

// The restart policies that are tried. Each says when Docker starts a container
// again by itself.
const (
	always        = "always"
	unlessStopped = "unless-stopped"
)

// socket is where the machine has the socket of its Docker, and where the
// controller finds it.
const socket = "/var/run/docker.sock"

// returnTime is how long the controller has to run again once Docker answers.
const returnTime = time.Minute

// again waits so long until the controller runs after an absence of Docker, and
// tells how it came to. When Docker did not start it, or left it with a socket that
// nobody hears, the trial starts it, so that the job has an end to tell.
func (r *running) again(ctx context.Context, live bool, gone time.Time, long time.Duration) (string, error) {
	name := controller.Name(r.name, "controller")
	limit := time.Now().Add(long)
	for {
		now, err := r.trial.stateOf(ctx, name)
		if err != nil {
			return "", err
		}
		runs := now.status == "running"
		switch {
		case runs && now.started.After(gone):
			return "Docker started the controller again", nil
		case runs && live:
			return r.hears(ctx, now.pid)
		case time.Now().Before(limit):
			if err := machine.Pause(ctx, time.Second); err != nil {
				return "", err
			}
		case now.status == "exited":
			seen := fmt.Sprintf("Docker did not start the controller again in %s", long)
			if err := r.help(ctx, "start"); err != nil {
				return seen, err
			}
			return seen + ", and the trial did", nil
		default:
			return fmt.Sprintf("Docker did not start the controller again in %s, and it is %s", long, now.status), nil
		}
	}
}

// hears tells whether a controller that ran on still has the way to Docker. A
// socket that was made again is another file, and the container keeps the old.
func (r *running) hears(ctx context.Context, pid string) (string, error) {
	same, err := r.sees(pid)
	switch {
	case err != nil:
		return "the controller ran on", fmt.Errorf("its docker.sock: %w", err)
	case same:
		return "the controller ran on, and its docker.sock is still the machine's", nil
	}
	const seen = "the controller ran on, and its docker.sock is no longer the machine's"
	if err := r.help(ctx, "restart"); err != nil {
		return seen, err
	}
	return seen + ", so the trial started it again", nil
}

// help starts the controller in the place of Docker. One that does not start
// brings no job to its end, so nobody waits for that end.
func (r *running) help(ctx context.Context, how string) error {
	_, err := r.trial.Docker(ctx, how, controller.Name(r.name, "controller"))
	if err != nil {
		r.deadline = time.Now()
	}
	return err
}

// sameFile says whether a path leads to one file in a container and on the
// machine. A link that leads out of the root of the container is an error: the
// kernel would follow it to the machine's own file, which is always the same.
func sameFile(root, path string) (bool, error) {
	inside, err := os.OpenRoot(root)
	if err != nil {
		return false, err
	}
	defer func() { _ = inside.Close() }() // Nothing was written in it.
	theirs, err := inside.Stat(strings.TrimPrefix(path, "/"))
	if err != nil {
		return false, err
	}
	ours, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	return os.SameFile(ours, theirs), nil
}

// state is what Docker says of a container.
type state struct {
	status  string
	started time.Time
	pid     string
}

func (t *Trial) stateOf(ctx context.Context, name string) (state, error) {
	text, err := t.quiet().Docker(ctx, "inspect", "--format", "{{.State.Status}} {{.State.StartedAt}} {{.State.Pid}}", name)
	if err != nil {
		return state{}, err
	}
	fields := strings.Fields(text)
	if len(fields) != 3 {
		return state{}, fmt.Errorf("the state of %s is %q", name, text)
	}
	started, err := time.Parse(time.RFC3339Nano, fields[1])
	return state{fields[0], started, fields[2]}, err
}

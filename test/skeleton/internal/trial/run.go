// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package trial

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/machine"
)

// running is a job under way, seen from the machine: its journal and its
// lane are read where Docker keeps the volumes, so an engine that is away
// hides neither.
type running struct {
	trial   *Trial
	name    string
	journal string
	lane    string
	// deadline is when the job should have ended by itself, and more.
	deadline time.Time
	// logs ends the reading of the logs, once it is told to.
	logs func()
}

// start gives a job to a controller of its own, made as the product's is: on
// the machine's network, with the socket, no capability and a read-only root.
func (t *Trial) start(ctx context.Context, task controller.Task) (*running, error) {
	text, err := json.Marshal(task)
	if err != nil {
		return nil, err
	}
	folder, err := filepath.Abs(filepath.Join(t.Output, task.Name))
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return nil, err
	}
	taskFile := filepath.Join(folder, "task.json")
	if err := atomicfile.Replace(taskFile, text, 0o644, -1, -1); err != nil {
		return nil, err
	}
	state := controller.Name(task.Name, "state")
	for _, arguments := range [][]string{
		{"volume", "create", "--label", ownLabel, state},
		{"volume", "create", "--label", ownLabel, task.Lane},
		{
			"run", "--detach", "--name", controller.Name(task.Name, "controller"),
			"--label", ownLabel, "--label", controller.Own,
			"--restart", "unless-stopped", "--network", "host", "--user", "0:0",
			"--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--read-only",
			"--volume", "/var/run/docker.sock:/var/run/docker.sock",
			"--volume", state + ":" + controller.State,
			"--volume", taskFile + ":" + controller.TaskPath + ":ro",
			ownImage,
		},
	} {
		if _, err := t.Docker(ctx, arguments...); err != nil {
			return nil, err
		}
	}
	r := &running{trial: t, name: task.Name, deadline: time.Now().Add(time.Duration(task.Limit)*time.Second + 3*time.Minute)}
	if r.journal, err = t.mountpoint(ctx, state); err != nil {
		return nil, err
	}
	r.journal = filepath.Join(r.journal, controller.JournalName)
	if r.lane, err = t.mountpoint(ctx, task.Lane); err != nil {
		return nil, err
	}
	r.logs = t.keepLogs(ctx, task.Name)
	return r, nil
}

func (t *Trial) mountpoint(ctx context.Context, volume string) (string, error) {
	return t.Docker(ctx, "volume", "inspect", "--format", "{{.Mountpoint}}", volume)
}

// events are the lines of the journal until now.
func (r *running) events() ([]controller.Event, error) {
	events, err := controller.ReadJournal(r.journal)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // The controller has not begun it.
	}
	return events, err
}

// until waits until the journal holds what is asked for. Nothing more comes
// of a job that is done, nor of a controller that starts again and again.
func (r *running) until(ctx context.Context, what string, holds func([]controller.Event) bool) ([]controller.Event, error) {
	for {
		events, err := r.events()
		if err != nil {
			return nil, err
		}
		if holds(events) {
			return events, nil
		}
		if _, done := controller.Find(events, controller.Done); done {
			return events, fmt.Errorf("the job was done before %s: %w", what, failure(events))
		}
		if time.Now().After(r.deadline) {
			return events, fmt.Errorf("%s did not come in the time of the job; the last that was told is %s", what, lastOf(events))
		}
		if err := r.steady(ctx); err != nil {
			return events, fmt.Errorf("%w; the last that was told is %s", err, lastOf(events))
		}
		if err := machine.Pause(ctx, 250*time.Millisecond); err != nil {
			return events, err
		}
	}
}

// steady says whether the controller falls again and again. An engine that
// does not answer says nothing about it.
func (r *running) steady(ctx context.Context) error {
	text, err := r.trial.quiet().Docker(ctx, "inspect", "--format", "{{.RestartCount}}", controller.Name(r.name, "controller"))
	if err != nil {
		return nil
	}
	if count, err := strconv.Atoi(text); err == nil && count >= 3 {
		return fmt.Errorf("the controller fell %d times", count)
	}
	return nil
}

// again starts the controller by hand when the engine came back without it, and
// says whether it had to. The engine takes a container that it has to end
// while it starts for one that somebody stopped, and does not start it again.
func (r *running) again(ctx context.Context) (bool, error) {
	name := controller.Name(r.name, "controller")
	status, err := r.trial.Docker(ctx, "inspect", "--format", "{{.State.Status}}", name)
	if err != nil || status != "exited" {
		return false, err
	}
	_, err = r.trial.Docker(ctx, "start", name)
	return true, err
}

func lastOf(events []controller.Event) string {
	if len(events) == 0 {
		return "nothing"
	}
	last := events[len(events)-1]
	return strings.TrimSpace(last.What + " " + last.Detail)
}

// finish waits for the end of the job, keeps what it left and takes its
// controller away.
func (r *running) finish(ctx context.Context) ([]controller.Event, error) {
	events, err := r.until(ctx, "the end", func(events []controller.Event) bool {
		_, done := controller.Find(events, controller.Done)
		return done
	})
	t := r.trial
	r.logs()
	err = errors.Join(err, copyFile(r.journal, filepath.Join(t.Output, r.name, controller.JournalName)))
	_, gone := t.Docker(ctx, "rm", "--force", controller.Name(r.name, "controller"))
	left, asked := t.quiet().Docker(ctx, "ps", "--all", "--filter", "label="+controller.JobLabel(r.name), "--format", "{{.Names}}")
	if left != "" {
		t.left = append(t.left, r.name+" left "+strings.Join(strings.Fields(left), ", "))
	}
	switch removed, ok := controller.Find(events, controller.Removed); {
	case !ok:
		t.untold = append(t.untold, r.name)
	case len(removed.Left) > 0 || removed.Detail != "":
		t.left = append(t.left, fmt.Sprintf("%s: %v %s", r.name, removed.Left, removed.Detail))
	default:
		t.told++
	}
	return events, errors.Join(err, gone, asked)
}

func copyFile(from, to string) error {
	text, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return atomicfile.Replace(to, text, 0o644, -1, -1)
}

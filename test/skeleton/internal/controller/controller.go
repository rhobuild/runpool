// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"path/filepath"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/engine"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/hostnet"
)

// JournalName is the file of the journal in the state folder.
const JournalName = "journal.jsonl"

// clearTime is how long the removal of a job may take.
const clearTime = 2 * time.Minute

// containers is what the controller asks of the engine of the machine.
type containers interface {
	Answers(ctx context.Context) error
	Image(ctx context.Context, name string) (engine.Image, error)
	Container(ctx context.Context, name string) (engine.Container, error)
	ClosedNetwork(ctx context.Context, name string, labels map[string]string) (netip.Prefix, error)
	Uplink(ctx context.Context, name string, labels map[string]string) (netip.Prefix, error)
	Join(ctx context.Context, name, container string) error
	Ranges(ctx context.Context) ([]netip.Prefix, error)
	Volume(ctx context.Context, name string, labels map[string]string) error
	Create(ctx context.Context, s engine.Spec) (string, error)
	Copy(ctx context.Context, id string, tar io.Reader) error
	Start(ctx context.Context, id string) error
	Input(ctx context.Context, id, line string) error
	Words(ctx context.Context, id string, since time.Time, to io.Writer) error
	Wait(ctx context.Context, id string) (int, error)
	Owned(ctx context.Context, label string) ([]string, error)
	Remove(ctx context.Context, label string) error
}

// Controller runs one task, once, and then stays up as the product does.
type Controller struct {
	task    Task
	journal *Journal
	engine  containers
	own     engine.Container
	// links reads the networks of the machine.
	links func() ([]hostnet.Link, error)
	// root is where the controller's own image holds what it gives to a job.
	root  string
	stand *stand
	// broken holds the first failure of what runs beside the job.
	broken chan error
}

// Serve does the task that it finds, or goes on with the one that it had
// begun, and ends when it is told to. Its end is not the end of a capsule.
func Serve(ctx context.Context, aloud io.Writer) error {
	task, err := ReadTask(TaskPath)
	if err != nil {
		return err
	}
	journal, past, err := OpenJournal(filepath.Join(State, JournalName), aloud)
	if err != nil {
		return err
	}
	defer func() { _ = journal.Close() }() // Each line was made sure of.
	e, err := engine.New(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = e.Close() }() // Nothing is left unasked.
	c := &Controller{task: task, journal: journal, engine: e, links: hostnet.Links, root: "/", broken: make(chan error, 1)}
	if c.own, err = self(ctx, e); err != nil {
		return errors.Join(err, journal.Write(Event{What: Failed, Detail: err.Error()}))
	}
	if err := journal.Write(Event{What: Self, Container: c.own.ID, Image: c.own.Image}); err != nil {
		return err
	}
	if _, done := Find(past, Done); !done {
		if err := c.once(ctx, past); err != nil {
			return err
		}
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-c.broken:
		return err
	}
}

// fail keeps the first failure of something that runs beside the job.
func (c *Controller) fail(err error) {
	select {
	case c.broken <- err:
	default:
	}
}

// once brings the job to its end and leaves nothing of it. A controller that
// is told to end in the middle leaves all as it is: whoever comes after it
// finds the job in the journal.
func (c *Controller) once(ctx context.Context, past []Event) error {
	working, cancel := context.WithTimeout(ctx, c.task.limit())
	defer cancel()
	if c.task.Watch {
		if err := c.look(working); err != nil {
			return err
		}
	}
	code, err := c.run(working, past)
	if ctx.Err() != nil {
		return nil
	}
	last := Event{What: Ended, Code: &code, Detail: c.neighbour(ctx)}
	if err != nil {
		last = Event{What: Failed, Detail: err.Error()}
	}
	if err := c.journal.Write(last); err != nil {
		return err
	}
	if c.stand != nil {
		if err := c.stand.verdict(c.journal); err != nil {
			return err
		}
	}
	return c.clear(ctx)
}

// look starts to tell the networks of the machine and asks GitHub's address
// for an answer.
func (c *Controller) look(ctx context.Context) error {
	go func() {
		if err := watchNetworks(ctx, c.journal); err != nil {
			c.fail(errors.Join(err, c.journal.Write(Event{What: Failed, Detail: err.Error()})))
		}
	}()
	said, err := reach(ctx, github)
	if err != nil {
		said = "not reached: " + err.Error()
	}
	return c.journal.Write(Event{What: Reached, Detail: said})
}

// run begins the job, or takes up the one that the journal names.
func (c *Controller) run(ctx context.Context, past []Event) (int, error) {
	if _, began := Find(past, Began); !began {
		if err := c.journal.Write(Event{What: Began}); err != nil {
			return 0, err
		}
		return c.life(ctx)
	}
	made, ok := Find(past, Made)
	if err := c.journal.Write(Event{What: Resumed, Container: made.Container}); err != nil {
		return 0, err
	}
	if !ok {
		return 0, errors.New("the capsule was never made")
	}
	if _, sent := Find(past, Sent); !sent {
		return 0, errUnsent
	}
	return c.end(ctx, made.Container, c.follow(ctx, made.Container, time.Now(), true))
}

// clear removes all that goes with the job, and tells what is left.
func (c *Controller) clear(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, clearTime)
	defer cancel()
	label := JobLabel(c.task.Name)
	detail := ""
	if err := c.engine.Remove(ctx, label); err != nil {
		detail = err.Error()
	}
	left, err := c.engine.Owned(ctx, label)
	if err != nil {
		return fmt.Errorf("what is left of the job: %w", err)
	}
	if err := c.journal.Write(Event{What: Removed, Left: left, Detail: detail}); err != nil {
		return err
	}
	return c.journal.Write(Event{What: Done})
}

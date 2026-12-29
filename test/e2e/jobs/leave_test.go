// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/compose"
	"github.com/rhobuild/runpool/v2/internal/engine"
)

// The parts of the clean up that go before the scale sets, with what each one has at most: a Docker or a GitHub
// that hangs in one of them leaves time for the next.
const (
	cancels = 40 * time.Second // the runs that are not over
	drains  = 25 * time.Second // the jobs, once their runs were cancelled
	halts   = 10 * time.Second // the controller, which would make the sets again
)

// leave takes away all that this test made, at GitHub and here, in what is left of the time of the run. The runs
// go first: one whose runner is taken away stays in progress at GitHub until its own limit.
func (c *controller) leave(t *testing.T) {
	over := errors.New("the time that the run has for its clean up ended")
	ctx, done := context.WithDeadlineCause(context.WithoutCancel(t.Context()), c.clock.at(cleared), over) //nolint:forbidigo // the test has ended, and what it made has to leave
	defer done()
	within := func(limit time.Duration, does func(ctx context.Context)) {
		part, enough := context.WithTimeout(ctx, limit)
		defer enough()
		does(part)
	}
	var beside sync.WaitGroup
	within(cancels, func(ctx context.Context) {
		if t.Failed() {
			beside.Go(func() { c.tell(ctx, t) }) // before the containers leave, whose log it reads
		}
		c.check(ctx, t, c.place.Clear(ctx))
		beside.Wait()
	})
	within(drains, func(ctx context.Context) {
		if err := again(ctx, c.idle); err != nil {
			t.Log(c.place.Public("what still runs here is taken away now: " + err.Error()))
		}
	})
	// `docker compose down` leaves the container of a command, and with it the volume.
	within(halts, func(ctx context.Context) {
		still, err := c.types(ctx, "docker ps --all --quiet --filter=label="+project+c.mark)
		if still != "" {
			_, stays := c.types(ctx, "docker rm --force "+still)
			err = errors.Join(err, stays)
		}
		c.check(ctx, t, err)
	})
	beside.Go(func() {
		left, unlisted := c.has(ctx)
		stuck := engine.RemoveAll(ctx, c.engine, left)
		_, stay := c.types(ctx, compose.Down+" --volumes")
		c.check(ctx, t, errors.Join(unlisted, stuck, stay))
	})
	c.check(ctx, t, again(ctx, c.clear))
	beside.Wait()
}

// idle is an error while a job runs on this machine.
func (c *controller) idle(ctx context.Context) error {
	left, err := c.has(ctx)
	if slices.ContainsFunc(left, func(o engine.Object) bool { return o.Owner.Part == engine.PartCapsule && o.State.Running }) {
		err = errors.New("a job still runs")
	}
	return err
}

// tell says what corrects a failure with no second run.
func (c *controller) tell(ctx context.Context, t *testing.T) {
	_, unread := c.status(ctx) // One that was read before is told all the same.
	log, silent := c.command(ctx, "docker compose logs --no-color --no-log-prefix --tail=150").CombinedOutput()
	there, unlisted := c.types(ctx, "docker ps --all")
	held, unwritten := json.MarshalIndent(c.last, "", " ")
	t.Log(c.place.Public(fmt.Sprintf("the controller said:\n%s\nthe containers are:\n%s\nthe status was:\n%s", log, there, held)))
	c.check(ctx, t, errors.Join(unread, silent, unlisted, unwritten))
}

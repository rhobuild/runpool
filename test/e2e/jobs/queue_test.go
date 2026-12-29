// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package jobs_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/status"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
	"github.com/rhobuild/runpool/v2/test/summary"
)

// ending is the time that a job has until GitHub has seen its end. It may have to wait for room before.
const ending = 90 * time.Second

// job is one that this test queued, alone in its run.
type job struct {
	name, profile string
	run           place.Batch
	record        place.Record // as GitHub had it last
}

// queue has GitHub send a job to whoever has a label.
func (c *controller) queue(ctx context.Context, t *testing.T, at place.Address, label string, asked place.Job) *job {
	t.Helper()
	j := &job{name: asked.Name, profile: c.mark}
	if label != c.mark {
		j.profile = c.moves()
	}
	asked.RunsOn.Labels = []string{label}
	var err error
	j.run, err = c.place.Queue(ctx, at, asked)
	c.must(ctx, t, err)
	c.jobs = append(c.jobs, j)
	return j
}

// read asks GitHub how a job stands.
func (c *controller) read(ctx context.Context, j *job) error {
	all, err := c.place.Jobs(ctx, j.run)
	if err == nil && len(all) != 1 {
		err = fmt.Errorf("GitHub has %d jobs in the run of %s", len(all), j.name)
	}
	if err == nil {
		j.record = all[0]
	}
	return err
}

// begins waits until a runner has a job.
func (c *controller) begins(ctx context.Context, t *testing.T, j *job) {
	t.Helper()
	c.until(ctx, t, j.name+" has a runner", ending, func(ctx context.Context) (bool, error) {
		err := c.read(ctx, j)
		return j.record.State == "in_progress" && j.record.Runner != "", err
	})
}

// ends waits until GitHub has seen a job end: with this result, at its first attempt, and on a runner of this
// machine, which is the one that it had before.
func (c *controller) ends(ctx context.Context, t *testing.T, j *job, result string, limit time.Duration) {
	t.Helper()
	before := j.record.Runner
	c.until(ctx, t, "GitHub has seen the end of "+j.name, limit, func(ctx context.Context) (bool, error) {
		err := c.read(ctx, j)
		return j.record.State == "completed", err
	})
	r := j.record
	if r.Result != result || r.Attempt != 1 || !strings.HasPrefix(r.Runner, c.mark+"-") || before != "" && r.Runner != before {
		t.Errorf("%s ended as %q, at the attempt %d, on %q; want %q, at the first, on %q", j.name, r.Result, r.Attempt, r.Runner, result, before)
	}
	summary.Tell(t, "%s waited %s and took %s", j.name, r.Started.Sub(r.Queued), r.Ended.Sub(r.Started))
	c.agrees(ctx, t, j)
}

// waited holds that a job got a runner only once one of two others had ended, which had all the room when it was
// queued. With room for a third one a job has its runner some six seconds later, so a shorter time says nothing.
func (c *controller) waited(t *testing.T, j, one, two *job) {
	t.Helper()
	const says = 10 * time.Second
	room := two.record.Ended
	if ended := one.record.Ended; !ended.IsZero() && ended.Before(room) {
		room = ended
	}
	if j.record.Started.Before(room) {
		t.Errorf("%s began %s before one of the two that ran had ended; want two at once, for which the machine has room", j.name, room.Sub(j.record.Started))
	} else if had := room.Sub(j.record.Queued); had < says {
		t.Skip(leftOut{fmt.Sprintf("the room was taken for %s after %s was queued, and less than %s says nothing", max(had, 0), j.name, says)})
	}
}

// agrees waits until the status has the end of these jobs as GitHub has it. It hears that from GitHub too, by
// another way, and some seconds later.
func (c *controller) agrees(ctx context.Context, t *testing.T, all ...*job) {
	t.Helper()
	limited, enough := context.WithTimeout(ctx, ending)
	defer enough()
	c.check(ctx, t, again(limited, func(ctx context.Context) error {
		now, err := c.status(ctx)
		for _, j := range all {
			if err == nil {
				err = differs(now, j)
			}
		}
		return err
	}))
}

// words are those that a scale set hears of the end of a job, by those of GitHub's REST API.
var words = map[string]string{"success": "succeeded", "failure": "failed", "cancelled": "canceled"}

// differs says what the status has otherwise than GitHub of a job, or nothing.
func differs(now status.Document, j *job) error {
	for _, one := range slices.Concat(now.Runners, now.History.Last) {
		if one.Name != j.record.Runner {
			continue
		}
		if it := one.Job; it != nil && it.Name == j.name && it.Result != nil && *it.Result == words[j.record.Result] && one.Profile == j.profile &&
			(j.record.Result != "success" || one.ExitCode != nil && *one.ExitCode == 0 && one.StopReason == nil) {
			return nil
		}
		return fmt.Errorf("GitHub says that %s ended as %s, and the status has it as %s", j.name, j.record.Result, shown(one))
	}
	return fmt.Errorf("the status has no runner %s, on which %s ended", j.record.Runner, j.name)
}

// only waits until no runner but the one of this job is left.
func (c *controller) only(ctx context.Context, t *testing.T, j *job) {
	t.Helper()
	c.until(ctx, t, "only the runner of "+j.name+" is left", ending, func(ctx context.Context) (bool, error) {
		now, err := c.status(ctx)
		return !slices.ContainsFunc(now.Runners, func(r status.Runner) bool { return r.State != state.RunnerRemoved && r.Name != j.record.Runner }), err
	})
}

// goes holds that a job still ran on its runner when the controller came back. One that had ended well by then
// says nothing of what was done to the controller.
func (c *controller) goes(t *testing.T, j *job) {
	t.Helper()
	at := slices.IndexFunc(c.last.Runners, func(r status.Runner) bool { return r.Name == j.record.Runner })
	switch {
	case at >= 0 && c.last.Runners[at].State == state.RunnerRegistered:
	case at < 0 || c.last.Runners[at].ExitCode != nil && *c.last.Runners[at].ExitCode == 0:
		t.Skip(leftOut{j.name + " ended before the controller was back"})
	default:
		t.Errorf("after the controller came back, the runner of %s is %s", j.name, shown(c.last.Runners[at]))
	}
}

// other leaves out a step that needs the second file, when the controller does not serve by it.
func (c *controller) other(t *testing.T) {
	t.Helper()
	if c.moved.IsZero() {
		t.Skip(leftOut{"the controller has the first file"})
	}
}

// look holds the status against GitHub for each job of the test, and that nothing of one is left here. A job
// that still runs is cancelled: the step that waits for it was left out.
func (c *controller) look(ctx context.Context, t *testing.T) {
	var ran []*job
	for _, j := range c.jobs {
		if j.record.State != "completed" {
			t.Logf("%s is cancelled if it still runs", j.name)
			c.must(ctx, t, c.place.Cancel(ctx, j.run))
			c.until(ctx, t, "GitHub has seen the end of "+j.name, ending, func(ctx context.Context) (bool, error) {
				err := c.read(ctx, j)
				return j.record.State == "completed", err
			})
		}
		if j.record.Runner != "" {
			ran = append(ran, j)
		}
	}
	c.agrees(ctx, t, ran...)
	c.until(ctx, t, "the status has them as jobs that are over, and nothing of one is here", ending, func(ctx context.Context) (bool, error) {
		now, err := c.status(ctx)
		if err == nil && (len(now.Runners) > 0 || now.History.Total != len(ran)) {
			err = fmt.Errorf("the status has %d jobs that are over and the runners %s; want the %d jobs of this test and none", now.History.Total, shown(now.Runners), len(ran))
		}
		left, unread := c.has(ctx)
		return !slices.ContainsFunc(left, func(o engine.Object) bool { return o.Owner.Part != engine.PartUplink }), errors.Join(err, unread)
	})
}

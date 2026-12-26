// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package trial

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/controller"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/job"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
)

// absence is one way in which the engine goes away, and the restart policy of
// the controller that it leaves behind.
type absence struct {
	line   string
	live   bool
	killed bool
	policy string
}

// After an orderly restart both policies start the same containers, but for
// one that a person stopped. So that way is tried with one of them.
var allAbsences = []absence{
	{line: result.RestartOff, policy: always},
	{line: result.KillOffUnless, killed: true, policy: unlessStopped},
	{line: result.KillOffAlways, killed: true, policy: always},
	{line: result.RestartOn, live: true, policy: always},
	{line: result.KillOnUnless, live: true, killed: true, policy: unlessStopped},
	{line: result.KillOnAlways, live: true, killed: true, policy: always},
}

// holdSeconds is how long a job is held: enough for the engine to go and come
// back, with a good part left after that.
const holdSeconds = 60

// firstTicks are asked for before the engine goes away. A job that was never
// well would tell nothing of what the absence did to it.
const firstTicks = 5

// absences runs one job for each way. Whether the job lives is what is asked,
// so neither answer is a failure of the trial; no answer is. What was seen
// before a failure is told with it. The silent capsule that comes last has to
// end by itself, so there a no is a failure too.
func (t *Trial) absences(ctx context.Context) error {
	var failures []error
	for _, one := range allAbsences {
		seen, err := t.absence(ctx, one)
		failures = append(failures, t.line(one.answer(seen, err)))
	}
	seen, err := t.silentAway(ctx)
	failures = append(failures, t.line(result.Of(result.NoOrderAway, seen, err)))
	return errors.Join(append(failures, t.clear(ctx))...)
}

func (one absence) answer(seen string, err error) result.Line {
	if err != nil {
		return result.Line{Name: one.line, Answer: result.Unjudged, Detail: phrases(seen, err.Error())}
	}
	return told(one.line, seen)
}

func (t *Trial) absence(ctx context.Context, one absence) (string, error) {
	if err := t.LiveRestore(ctx, one.live); err != nil {
		return "", err
	}
	return t.through(ctx, one, t.away(one))
}

// away is how the engine goes: by a fault of its own, or in order.
func (t *Trial) away(one absence) func(context.Context) error {
	if one.killed {
		return t.Kill
	}
	return t.Restart
}

// through takes the engine away in the middle of a job, and tells what became
// of the controller, of the two containers that were stopped by hand and of the
// job.
func (t *Trial) through(ctx context.Context, one absence, away func(context.Context) error) (seen string, err error) {
	defer func() { err = errors.Join(err, t.dropTwo(ctx, one.line)) }()
	if err := t.stopTwo(ctx, one.line); err != nil {
		return "", err
	}
	plan := t.plan(job.Hold, "")
	plan.Seconds = holdSeconds
	r, err := t.start(ctx, controller.Task{
		Name: one.line, Image: runnerImage, Lane: "runpool-skeleton-" + one.line,
		Patience: 300, Limit: 10 * 60, Plan: plan,
	}, one.policy)
	if err != nil {
		return "", err
	}
	if err := r.well(ctx); err != nil {
		_, endErr := r.finish(ctx)
		return "", errors.Join(err, endErr)
	}
	gone := time.Now()
	awayErr := away(ctx)
	back := time.Now()
	came, againErr := r.again(ctx, one.live, gone, returnTime)
	events, err := r.finish(ctx)
	stay, stayErr := t.lookAtTwo(ctx, one.line)
	seen = phrases(came, stay)
	if err := errors.Join(awayErr, againErr, err, stayErr); err != nil {
		return seen, err
	}
	ticks, err := result.Read[job.Tick](filepath.Join(r.lane, job.TickFile))
	if err != nil {
		return seen, err
	}
	lived, err := tell(events, ticks, gone, back)
	return phrases(seen, lived), err
}

// phrases joins what was seen, without what was not.
func phrases(all ...string) string {
	return strings.Join(slices.DeleteFunc(all, func(one string) bool { return one == "" }), "; ")
}

// well waits until the held job has ticked some times with all in its place.
func (r *running) well(ctx context.Context) error {
	_, err := r.until(ctx, "a job that is well", func([]controller.Event) bool {
		ticks, err := result.Read[job.Tick](filepath.Join(r.lane, job.TickFile))
		if errors.Is(err, fs.ErrNotExist) {
			return false
		}
		good := 0
		for _, tick := range ticks {
			if tick.Container && tick.Outside {
				good++
			}
		}
		return err == nil && good >= firstTicks
	})
	return err
}

// tell puts the answer in words: whether the job lives, what is told of it
// and what is left.
func tell(events []controller.Event, ticks []job.Tick, gone, back time.Time) (string, error) {
	after, inside, outside := 0, 0, 0
	for _, tick := range ticks {
		if tick.At.Before(back) {
			continue
		}
		after++
		if tick.Container {
			inside++
		}
		if tick.Outside {
			outside++
		}
	}
	var said []string
	for _, event := range events {
		if event.At.Before(gone) {
			continue
		}
		text := event.What
		switch {
		case event.Code != nil:
			text += fmt.Sprintf(" with %d (%s)", *event.Code, event.Detail)
		case event.Word != nil:
			text += " " + spoken(*event.Word)
		case event.Detail != "":
			text += fmt.Sprintf(" (%s)", event.Detail)
		}
		said = append(said, text)
	}
	removed, ok := controller.Find(events, controller.Removed)
	if !ok {
		return "", fmt.Errorf("nobody told what is left; what was told is %s", strings.Join(said, ", "))
	}
	_, failed := controller.Find(events, controller.Failed)
	ended, ok := controller.Find(events, controller.Ended)
	if !ok && !failed {
		return "", fmt.Errorf("nobody told how the job ended; what was told is %s", strings.Join(said, ", "))
	}
	lives := "the job ended with the engine"
	if ok && ended.Code != nil && *ended.Code == jobCode {
		lives = "the job lived to its end"
	}
	return fmt.Sprintf("%s: the engine was away for %s, and in %d seconds after it the container inside was there in %d and the way out in %d; told: %s; left: %s",
		lives, back.Sub(gone).Round(time.Millisecond), after, inside, outside,
		strings.Join(slices.Compact(said), ", "), list(removed.Left)), nil
}

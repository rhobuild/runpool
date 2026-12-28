// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

// serves is how long a set may take to be given the jobs that waited for its labels, and
// watched how long it is asked for them.
const (
	serves  = 6 * time.Minute
	watched = 7 * time.Minute
)

var labelBeforeItsSet = Question{
	Name: "label-before-its-set",
	Asks: "A job that was queued while no set held its label, or after the set that held it was removed, goes within 6 min to a set " +
		"that is made with that label.",
	Else:  "The pages say that such a job has to be cancelled and run again.",
	Whole: 5, Short: 1, Lanes: 3,
	ask: func(ctx context.Context, at place.Place, rounds, lanes int) (Answer, error) {
		return judged(ctx, at, rounds, lanes, wait, judgeWaits)
	},
}

// waiting is how an answer tells of the two jobs of a round, by their places.
var waiting = [2]string{"a label that no set had held", "the label of a set that was removed"}

// waited is what came of one of these jobs: whether a set was given it, how long after the
// first of the new sets was about to be made, and whether it strayed, to a set without its
// label or twice.
type waited struct {
	came, strayed bool
	took          time.Duration
}

// wrong is what nothing that comes later makes right.
func (w waited) wrong() bool { return w.strayed || w.took > serves }

// judgeWaits holds when both jobs of each round came in time. A job that is not in its round
// is one of which that cannot tell.
func judgeWaits(all []map[int]waited) Answer {
	answer := Answer{Holds: true}
	for job, told := range waiting {
		var known, right, late, never, strayed int
		var longest time.Duration
		for _, round := range all {
			one, ok := round[job]
			if !ok {
				continue
			}
			known++
			longest = max(longest, one.took)
			switch {
			case one.strayed:
				strayed++
			case !one.came:
				never++
			case one.wrong():
				late++
			default:
				right++
			}
		}
		answer.Holds = answer.Holds && right == len(all)
		said := fmt.Sprintf("%s: %d of %d jobs went to the new set in %s, %d later, %d never, and %d to another set or twice",
			told, right, known, serves, late, never, strayed)
		if known > never {
			said += fmt.Sprintf("; the longest that came took %s", longest.Round(time.Millisecond))
		}
		answer.Saw = append(answer.Saw, said)
	}
	return answer
}

// wait removes a set whose one label is its name, queues a job for a label that nobody ever
// held and one for that label, and only then makes the sets that hold them.
func wait(ctx context.Context, r *round) (map[int]waited, error) {
	unheld, removed := word(), word()
	if err := leave(ctx, r, removed); err != nil {
		return nil, err
	}
	c := newCrew(r)
	batch, err := c.queue(ctx, []errand{
		{told: waiting[0], asks: place.RunsOn{Labels: []string{unheld}}, to: []int{0}},
		{told: waiting[1], asks: place.RunsOn{Labels: []string{removed}}, to: []int{1}},
	}, 0, 0)
	if err != nil {
		return nil, err
	}
	// The jobs have to be found waiting by the sets, and not to arrive with them.
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(settles):
	}
	begun := time.Now()
	for _, labels := range [][]string{{unheld}, {removed, word()}} {
		if _, err := c.add(ctx, offer{at: here, name: word(), labels: labels}); err != nil {
			return nil, err
		}
	}
	if err = c.announce(ctx, len(c.jobs), watched-time.Since(begun), c.came); err == nil {
		err = c.idle(ctx, batch)
	}
	seen := map[int]waited{}
	for job, sets := range c.shares() {
		seen[job] = waited{strayed: c.jobs[job].wrong(sets)}
	}
	for job, at := range c.first() {
		seen[job] = waited{came: true, strayed: seen[job].strayed, took: at.Sub(begun)}
	}
	if err != nil {
		maps.DeleteFunc(seen, func(_ int, one waited) bool { return !one.wrong() })
	}
	return seen, r.despite(err, len(seen) > 0)
}

// leave makes a set whose one label is its name, has GitHub go by it, and removes it.
func leave(ctx context.Context, r *round, name string) error {
	c := newCrew(r)
	l, err := c.add(ctx, offer{at: here, name: name})
	if err != nil {
		return err
	}
	if err := errors.Join(c.announce(ctx, 1, noted, never), l.end(ctx)); err != nil {
		return err
	}
	return l.client.DeleteRunnerScaleSet(ctx, l.set)
}

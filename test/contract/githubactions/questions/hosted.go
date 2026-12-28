// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/rhobuild/runpool/v2/internal/labels"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

const (
	// githubs is a label of GitHub's own machines.
	githubs = "ubuntu-24.04"
	// spares is the most jobs that each half of this question queues. Each one may run on
	// a machine that GitHub counts by the minute, so they are never asked for again.
	spares = 20
)

var aWordOfGitHub = Question{
	Name: "a-word-of-github",
	Asks: "A job that asks for a label of GitHub's own machines, and that a set holds too, goes to the set while that has room, and waits " +
		"for it while it has none.",
	Else:  "The configuration goes on refusing the labels of GitHub's own machines.",
	Whole: spares, Lanes: 1,
	ask: func(ctx context.Context, at place.Place, rounds, _ int) (Answer, error) {
		if rounds > spares {
			return Answer{}, fmt.Errorf("%d jobs are more than the %d that may run on GitHub's own machines", rounds, spares)
		}
		r := &round{Place: at}
		roomed, full, err := halves(ctx, r, rounds)
		r.over(ctx)
		if err != nil {
			return Answer{}, errors.Join(append(r.amiss, err)...)
		}
		answer := judgeFates(roomed, full)
		answer.Amiss = r.amiss
		return answer, nil
	},
}

// halves gives what came of so many jobs that were queued while a set had room for them, and
// of as many while it had none.
func halves(ctx context.Context, r *round, jobs int) (roomed, full []fate, err error) {
	name := word()
	c := newCrew(r)
	if _, err := c.add(ctx, offer{at: here, name: name, labels: []string{githubs}}); err != nil {
		return nil, nil, err
	}
	if err := alone(ctx, r, name); err != nil {
		return nil, nil, err
	}
	if roomed, err = c.fates(ctx, jobs, jobs); err != nil {
		return nil, nil, err
	}
	if full, err = c.fates(ctx, jobs, 0); err != nil {
		return nil, nil, err
	}
	return roomed, full, alone(ctx, r, name)
}

// alone refuses to go on while another set than the one of a name may be given the jobs. The
// word is one for everybody, and another run may have one, or have left it behind. The one of
// the name has to be told there with the word, or the list would hide any other.
func alone(ctx context.Context, r *round, name string) error {
	listed := false
	for _, at := range []place.Address{here, place.Organization} {
		sets, err := r.Sets(ctx, at)
		if err != nil {
			return err
		}
		for _, one := range sets {
			var has []string
			for _, label := range one.Labels {
				has = append(has, label.Name)
			}
			if !(labels.Set{Labels: has}).Holds([]string{githubs}) {
				continue
			}
			if one.Name != name {
				return fmt.Errorf("another scale set of the %s holds %s, and may have been given the jobs", at, githubs)
			}
			listed = true
		}
	}
	if !listed {
		return fmt.Errorf("the list of scale sets does not tell that the one of this question holds %s, so it may hide another", githubs)
	}
	return nil
}

// fate is what came of a job: whether the set was given it with the room that it had, or only
// once it had room for every one, and whether a machine of GitHub's own ran it.
type fate struct{ given, late, hosted bool }

// judgeFates holds when the set was given every job while it had room, and with none got each
// one later, and no machine of GitHub's own had any.
func judgeFates(roomed, full []fate) Answer {
	answer := Answer{Holds: true}
	for _, half := range []struct {
		when string
		all  []fate
		want fate
	}{{"with room", roomed, fate{given: true}}, {"with none", full, fate{late: true}}} {
		given, late, hosted := 0, 0, 0
		for _, one := range half.all {
			answer.Holds = answer.Holds && one == half.want
			if one.given {
				given++
			}
			if one.late {
				late++
			}
			if one.hosted {
				hosted++
			}
		}
		answer.Saw = append(answer.Saw, fmt.Sprintf("%s: of %d jobs, %d went to the set, %d only once it had room for all, and %d to a machine of GitHub's own",
			half.when, len(half.all), given, late, hosted))
	}
	return answer
}

// fates queues jobs for the word while the set announces a number, then has it announce room
// for every job that it was asked for, and gives what came of each new one.
func (c *crew) fates(ctx context.Context, jobs, room int) ([]fate, error) {
	begun := len(c.jobs)
	batch, err := c.give(ctx, slices.Repeat([]errand{{asks: place.RunsOn{Labels: []string{githubs}}, to: []int{0}}}, jobs), time.Second, room)
	if err != nil {
		return nil, err
	}
	raised := time.Now()
	if err := c.announce(ctx, len(c.jobs), told, c.came); err != nil {
		return nil, err
	}
	hosted, err := c.ran(ctx, batch)
	if err != nil {
		return nil, err
	}
	all, given := make([]fate, jobs), c.first()
	for i := range all {
		at, came := given[begun+i]
		all[i] = fate{given: came && at.Before(raised), late: came && !at.Before(raised), hosted: hosted[begun+i]}
	}
	return all, nil
}

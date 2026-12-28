// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

// scene is the sets of a round and its jobs. Each word in it is one that nothing else at
// GitHub has, and an answer tells it by a letter.
type scene struct {
	sets []offer
	jobs []errand
	// backwards makes the last of the sets first.
	backwards bool
}

// sharing is the sets that were given each job of a round, by the places of both. Nobody was
// given one that has none, and of one that is not here the round cannot tell.
type sharing map[int][]int

// split gives the sharing of a scene.
func split(ctx context.Context, r *round, s scene) (sharing, error) {
	c := newCrew(r)
	sets := slices.Clone(s.sets)
	if s.backwards {
		slices.Reverse(sets)
	}
	for _, one := range sets {
		if _, err := c.add(ctx, one); err != nil {
			return nil, err
		}
	}
	if s.backwards {
		slices.Reverse(c.lines) // each has its place in the scene, whenever it was made
	}
	return c.share(ctx, s.jobs)
}

// share queues the jobs of a round and gives which sets were given each one. Every set has
// room for all of them, so none is left out for want of it.
func (c *crew) share(ctx context.Context, jobs []errand) (sharing, error) {
	batch, err := c.give(ctx, jobs, 0, len(jobs))
	given := c.shares()
	if err == nil {
		err = errors.Join(c.idle(ctx, batch), c.proved(given))
	}
	if err != nil {
		maps.DeleteFunc(given, func(job int, sets []int) bool { return !jobs[job].wrong(sets) })
	}
	return given, c.at.despite(err, len(given) > 0)
}

// proved refuses a round of which a set may be one that no job can reach.
func (c *crew) proved(given sharing) error {
	for job, one := range c.jobs {
		if one.proves && len(given[job]) == 0 {
			return fmt.Errorf("%s went to nobody, so the round does not know whether jobs reach its set", one.told)
		}
	}
	return nil
}

// give queues jobs once every set has announced a number, and comes back when each one that
// a set may have has come, or had its time, and then nothing more did.
func (c *crew) give(ctx context.Context, jobs []errand, lasts time.Duration, room int) (place.Batch, error) {
	if err := c.announce(ctx, room, noted, never); err != nil {
		return place.Batch{}, err
	}
	batch, err := c.queue(ctx, jobs, lasts, room)
	if err != nil {
		return batch, err
	}
	if err := c.announce(ctx, room, told, c.came); err != nil {
		return batch, err
	}
	return batch, c.announce(ctx, room, settles, never)
}

// came says that every job has come that a set may be given.
func (c *crew) came() bool {
	for job, sets := range c.shares() {
		if len(sets) == 0 && len(c.jobs[job].to) > 0 {
			return false
		}
	}
	return true
}

// shares tells where each job went until now. One that lapsed comes again, and that is no
// second time when it comes to a set that may have it.
func (c *crew) shares() sharing {
	given, last := sharing{}, map[int]time.Time{}
	for job := range c.jobs {
		given[job] = nil
	}
	for _, one := range c.arrivals() {
		again := !last[one.job].IsZero() && one.assigned.Sub(last[one.job]) >= lapses
		last[one.job] = one.assigned
		if !again || c.jobs[one.job].wrong([]int{one.set}) {
			given[one.job] = append(given[one.job], one.set)
		}
	}
	return given
}

// judgeShares holds when each job of each round went once, to a set that may be given it, or
// to nobody when none may. It tells the share of every one.
func judgeShares(all []sharing, s scene) Answer {
	answer := Answer{Holds: true}
	for number, job := range s.jobs {
		got, nobody, often, right, known := make([]int, len(s.sets)), 0, 0, 0, 0
		for _, one := range all {
			sets, ok := one[number]
			if !ok {
				continue
			}
			known++
			switch {
			case len(sets) == 0:
				nobody++
			case len(sets) > 1:
				often++
			default:
				got[sets[0]]++
			}
			if !job.wrong(sets) && (len(sets) == 0) == (len(job.to) == 0) {
				right++
			}
		}
		answer.Holds = answer.Holds && right == len(all)
		said := []string{fmt.Sprintf("%s: %d of %d jobs went as they have to", job.told, right, known)}
		for i, n := range got {
			if n > 0 {
				said = append(said, fmt.Sprintf("%d to %s", n, s.sets[i].told))
			}
		}
		if nobody > 0 {
			said = append(said, fmt.Sprintf("%d to nobody", nobody))
		}
		if often > 0 {
			said = append(said, fmt.Sprintf("%d more than once", often))
		}
		answer.Saw = append(answer.Saw, strings.Join(said, ", "))
	}
	return answer
}

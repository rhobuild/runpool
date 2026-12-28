// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

var readingAtZero = Question{
	Name:  "reading-at-zero",
	Asks:  "Reading a set by its number tells its assigned jobs while it announces 0.",
	Else:  "Runpool takes the number from the last message alone.",
	Whole: 20, Short: 1, Lanes: Lanes,
	ask: func(ctx context.Context, at place.Place, rounds, lanes int) (Answer, error) {
		return judged(ctx, at, rounds, lanes, readAtZero, judgeReadings)
	},
}

// reading is what a set that was read said, or nil, and whether a message had
// announced the job that waited.
type reading struct {
	said      *scaleset.RunnerScaleSetStatistic
	announced bool
}

func (r reading) right() bool { return r.said != nil && r.said.TotalAssignedJobs == 1 }

func judgeReadings(all []reading) Answer {
	right, silent, shown, announced := 0, 0, 0, 0
	for _, one := range all {
		if one.right() {
			right++
		}
		if one.said == nil {
			silent++
		} else if one.said.TotalAvailableJobs > 0 {
			shown++
		}
		if one.announced {
			announced++
		}
	}
	return Answer{Holds: right == len(all), Saw: []string{
		fmt.Sprintf("%d readings of %d told the one job that was assigned, and %d told no number", right, len(all), silent),
		fmt.Sprintf("%d showed the job that waited, and in %d a message had announced it", shown, announced),
	}}
}

// listen makes one set whose one label is its name, and gives jobs that ask for it.
func listen(ctx context.Context, r *round, jobs int) (*crew, []errand, error) {
	name := word()
	c := newCrew(r)
	_, err := c.add(ctx, offer{at: here, name: name})
	return c, slices.Repeat([]errand{{asks: place.RunsOn{Labels: []string{name}}, to: []int{0}}}, jobs), err
}

// readAtZero has one job assigned and one that waits, announces 0, and reads the
// set.
func readAtZero(ctx context.Context, r *round) (reading, error) {
	c, jobs, err := listen(ctx, r, 2)
	if err != nil {
		return reading{}, err
	}
	batch, err := c.queue(ctx, jobs, 0, 1)
	if err != nil {
		return reading{}, err
	}
	if err := c.announce(ctx, 1, told, func() bool { return len(c.arrivals()) > 0 }); err != nil {
		return reading{}, err
	}
	if assigned := len(c.arrivals()); assigned != 1 {
		return reading{}, fmt.Errorf("%d jobs were assigned to a set that announced one", assigned)
	}
	if err := c.announce(ctx, 0, noted, never); err != nil {
		return reading{}, err
	}
	set, err := c.lines[0].client.GetRunnerScaleSetByID(ctx, c.lines[0].set)
	if err != nil {
		return reading{}, err
	}
	read := reading{set.Statistics, c.heard[0].waiting > 0}
	if !read.right() {
		err = c.idle(ctx, batch) // the job may have ended by then
	}
	return read, err
}

const (
	// soon is what 99 raises in 100 have to keep, and late what all have to.
	soon = 3 * time.Second
	late = 10 * time.Second
)

var raiseDelivers = Question{
	Name:  "raise-delivers",
	Asks:  "A raise from 0 brings a job that waited within 3 s in 99 cases of 100, and within 10 s in all.",
	Else:  "No set announces 0 while a machine has room.",
	Whole: 100, Short: 2, Lanes: Lanes,
	ask: func(ctx context.Context, at place.Place, rounds, lanes int) (Answer, error) {
		return judged(ctx, at, rounds, lanes, func(ctx context.Context, r *round) (raised, error) {
			waits := []time.Duration{5 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute}
			return raise(ctx, r, waits[r.number/lanes%len(waits)]) // the rounds that go at once end at once
		}, judgeRaises)
	},
}

// raised is how long a job took to come after a raise. One that never came took all the time
// that it had.
type raised struct {
	came bool
	took time.Duration
}

func judgeRaises(all []raised) Answer {
	var came []time.Duration
	slow, longest := 0, time.Duration(0)
	for _, one := range all {
		longest = max(longest, one.took)
		if one.took > soon {
			slow++
		}
		if one.came {
			came = append(came, one.took)
		}
	}
	said := fmt.Sprintf("%d raises of %d brought the job", len(came), len(all))
	if len(came) > 0 {
		slices.Sort(came)
		said += fmt.Sprintf(": the middle one took %s, and the longest %s",
			came[len(came)/2].Round(time.Millisecond), came[len(came)-1].Round(time.Millisecond))
	}
	return Answer{Holds: slow*100 <= max(len(all), 100) && longest <= late,
		Saw: []string{said, fmt.Sprintf("%d took more than %s, or never did", slow, soon)}}
}

// raise lets a job wait while its set announces 0, and times it from the poll that
// announces 1.
func raise(ctx context.Context, r *round, waits time.Duration) (raised, error) {
	c, jobs, err := listen(ctx, r, 1)
	if err != nil {
		return raised{}, err
	}
	// The job has to be queued under a 0, and not under what a new session has.
	if err := c.announce(ctx, 0, noted, never); err != nil {
		return raised{}, err
	}
	batch, err := c.queue(ctx, jobs, 0, 0)
	if err != nil {
		return raised{}, err
	}
	if err := c.announce(ctx, 0, waits, never); err != nil {
		return raised{}, err
	}
	if len(c.arrivals()) > 0 {
		return raised{}, errors.New("the job came while the set announced 0")
	}
	begun := time.Now()
	if err := c.announce(ctx, 1, told, func() bool { return len(c.arrivals()) > 0 }); err != nil {
		return raised{}, err
	}
	came := c.arrivals()
	if len(came) == 0 {
		return raised{took: told}, c.idle(ctx, batch)
	}
	if came[0].queued.After(begun) {
		return raised{}, errors.New("the job was queued after the raise, so it had not waited")
	}
	return raised{true, came[0].at.Sub(begun)}, nil
}

var numberIsKept = Question{
	Name: "number-is-kept",
	Asks: "GitHub assigns no more jobs than the number that a set announces, and once the number is lowered below what the set has, " +
		"it assigns none and takes none back.",
	Else: "If it assigns more, a machine keeps a place free for each job over the number. " +
		"If it takes one back, no set announces fewer than the jobs that it has.",
	Whole: 10, Short: 1, Lanes: Lanes,
	ask: func(ctx context.Context, at place.Place, rounds, lanes int) (Answer, error) {
		return judged(ctx, at, rounds, lanes, keep, judgeKept)
	},
}

// few and many are the numbers that a set of ten jobs announces.
const few, many = 2, 5

// kept is the most jobs that a set had with each number: few, then many, then few
// again. lost is how many of the last ones it no longer had when it was read.
type kept struct {
	most [3]int
	lost int
}

// over says that the set had more jobs than a number, at any moment.
func (k kept) over() bool { return k.most[0] > few || k.most[1] > many || k.most[2] > many }

func judgeKept(all []kept) Answer {
	more, fewer, lost := 0, 0, 0
	var most [3]int
	for _, one := range all {
		if one.over() {
			more++
		}
		if one.lost > 0 {
			fewer++
		}
		lost = max(lost, one.lost)
		for i := range most {
			most[i] = max(most[i], one.most[i])
		}
	}
	return Answer{Holds: more == 0 && fewer == 0, Saw: []string{
		fmt.Sprintf("%d rounds of %d gave more than the number: the most that a set of ten jobs had was %d with the number %d, %d with %d, and %d with %d again",
			more, len(all), most[0], few, most[1], many, most[2], few),
		fmt.Sprintf("%d rounds of %d took jobs back once the number was lower: the most that a set lost was %d", fewer, len(all), lost),
	}}
}

// keep announces the three numbers to one set, and reads it.
func keep(ctx context.Context, r *round) (kept, error) {
	c, jobs, err := listen(ctx, r, 10)
	if err != nil {
		return kept{}, err
	}
	batch, err := c.queue(ctx, jobs, 0, few)
	if err != nil {
		return kept{}, err
	}
	var k kept
	for i, number := range []int{few, many, few} {
		k.most[i], err = c.fill(ctx, number)
		if err := r.despite(err, k.over()); err != nil {
			return kept{}, err
		}
	}
	left, err := c.left(ctx)
	if err == nil {
		k.most[2] = max(k.most[2], left) // the reading alone may tell of a job
		k.lost = k.most[2] - left
	}
	if k.over() || k.lost > 0 {
		// One that ended is not one that GitHub took back, and another comes in its place.
		ended := c.idle(ctx, batch)
		if errors.Is(ended, errEnded) {
			return kept{}, ended
		}
		err = errors.Join(err, ended)
	}
	return k, r.despite(err, k.over())
}

// fill announces a number until the set has as many jobs, and then for settles, and
// gives the most that it had. A set that was given fewer says nothing of what GitHub
// does once it has them.
func (c *crew) fill(ctx context.Context, number int) (int, error) {
	had := func() int { return max(c.heard[0].most, len(c.arrivals())) }
	err := c.announce(ctx, number, told, func() bool { return had() >= number })
	if err == nil && had() < number {
		err = fmt.Errorf("%d jobs came in %s to a set that announced %d", had(), told, number)
	}
	if err == nil {
		err = c.announce(ctx, number, settles, never)
	}
	if lapsed := c.lapsed(); lapsed != nil {
		return 0, lapsed // some may have come twice
	}
	return had(), err
}

// left is how many jobs the set has when it is read. A reading that tells no number
// proves nothing.
func (c *crew) left(ctx context.Context) (int, error) {
	set, err := c.lines[0].client.GetRunnerScaleSetByID(ctx, c.lines[0].set)
	if err != nil {
		return 0, err
	}
	if set.Statistics == nil {
		return 0, errors.New("the reading told no number")
	}
	return set.Statistics.TotalAssignedJobs, c.lapsed()
}

// lapsed refuses to count the jobs of a set once the first may have gone back by itself:
// that says nothing of the number.
func (c *crew) lapsed() error {
	came := c.arrivals()
	if len(came) == 0 {
		return nil
	}
	had := max(time.Since(came[0].at), time.Since(came[0].assigned)) // the two clocks may differ
	if had < lapses {
		return nil
	}
	return fmt.Errorf("the set had its first job for %s, and GitHub takes one back by itself after %s", had.Round(time.Second), lapses)
}

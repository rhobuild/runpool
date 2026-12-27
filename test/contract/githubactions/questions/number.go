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
	Whole: 20, Short: 1,
	Ask: func(ctx context.Context, at place.Place, rounds int) (Answer, error) {
		all, err := judged(ctx, rounds, func(ctx context.Context, _ int) (reading, error) { return readAtZero(ctx, at) })
		if err != nil {
			return Answer{}, err
		}
		right, silent, shown, announced := 0, 0, 0, 0
		for _, one := range all {
			switch {
			case one.said == nil:
				silent++
			case one.said.TotalAssignedJobs == 1:
				right++
			}
			if one.said != nil && one.said.TotalAvailableJobs > 0 {
				shown++
			}
			if one.announced {
				announced++
			}
		}
		return Answer{Holds: right == len(all), Saw: []string{
			fmt.Sprintf("%d readings of %d told the one job that was assigned, and %d told no number", right, len(all), silent),
			fmt.Sprintf("%d showed the job that waited, and in %d a message had announced it", shown, announced),
		}}, nil
	},
}

// reading is what a set that was read said, or nil, and whether a message had
// announced the job that waited.
type reading struct {
	said      *scaleset.RunnerScaleSetStatistic
	announced bool
}

// readAtZero has one job assigned and one that waits, announces 0, and reads the
// set.
func readAtZero(ctx context.Context, at place.Place) (_ reading, err error) {
	l, err := listen(ctx, at)
	if err != nil {
		return reading{}, err
	}
	defer func() { err = errors.Join(err, l.end(ctx)) }()
	batch, err := l.queue(ctx, 2, 1)
	if err != nil {
		return reading{}, err
	}
	defer func() { err = errors.Join(err, at.Cancel(ctx, batch)) }()
	if err := l.announce(ctx, 1, told, func() bool { return len(l.given) > 0 }); err != nil {
		return reading{}, err
	}
	if len(l.given) != 1 {
		return reading{}, fmt.Errorf("%d jobs were assigned to a set that announced one", len(l.given))
	}
	if err := l.announce(ctx, 0, 5*time.Second, never); err != nil {
		return reading{}, err
	}
	set, err := l.client.GetRunnerScaleSetByID(ctx, l.set)
	if err != nil {
		return reading{}, err
	}
	return reading{set.Statistics, l.waiting > 0}, nil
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
	Whole: 100, Short: 2,
	Ask: func(ctx context.Context, at place.Place, rounds int) (Answer, error) {
		all, err := judged(ctx, rounds, func(ctx context.Context, number int) (time.Duration, error) {
			waits := []time.Duration{5 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute}
			return raise(ctx, at, waits[number/lanes%len(waits)]) // the rounds that go at once end at once
		})
		if err != nil {
			return Answer{}, err
		}
		slices.Sort(all)
		slow := 0
		for _, one := range all {
			if one > soon {
				slow++
			}
		}
		longest := all[len(all)-1]
		return Answer{Holds: slow*100 <= max(len(all), 100) && longest <= late, Saw: []string{
			fmt.Sprintf("%d raises: the middle one took %s, and the longest %s", len(all), all[len(all)/2].Round(time.Millisecond), longest.Round(time.Millisecond)),
			fmt.Sprintf("%d took more than %s", slow, soon),
		}}, nil
	},
}

// raise lets a job wait while its set announces 0, and gives how long it took to
// come after the poll that announced 1. One that does not come took all the time
// that it had.
func raise(ctx context.Context, at place.Place, waits time.Duration) (_ time.Duration, err error) {
	l, err := listen(ctx, at)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, l.end(ctx)) }()
	// The job has to be queued under a 0, and not under what a new session has.
	if err := l.announce(ctx, 0, 5*time.Second, never); err != nil {
		return 0, err
	}
	batch, err := l.queue(ctx, 1, 0)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, at.Cancel(ctx, batch)) }()
	if err := l.announce(ctx, 0, waits, never); err != nil {
		return 0, err
	}
	if len(l.given) > 0 {
		return 0, errors.New("the job came while the set announced 0")
	}
	begun := time.Now()
	if err := l.announce(ctx, 1, told, func() bool { return len(l.given) > 0 }); err != nil {
		return 0, err
	}
	for _, job := range l.given {
		if job.queued.After(begun) {
			return 0, errors.New("the job was queued after the raise, so it had not waited")
		}
		return job.at.Sub(begun), nil
	}
	return told, nil
}

var numberIsKept = Question{
	Name:  "number-is-kept",
	Asks:  "GitHub assigns no more jobs than the number that a set announces, and none after the number was lowered below what the set has.",
	Else:  "A machine keeps a place free for each job over the number.",
	Whole: 10, Short: 1,
	Ask: func(ctx context.Context, at place.Place, rounds int) (Answer, error) {
		all, err := judged(ctx, rounds, func(ctx context.Context, _ int) ([3]int, error) { return keep(ctx, at) })
		if err != nil {
			return Answer{}, err
		}
		kept := 0
		var most [3]int
		for _, one := range all {
			if one == [3]int{few, many, many} {
				kept++
			}
			for i := range one {
				most[i] = max(most[i], one[i])
			}
		}
		return Answer{Holds: kept == len(all), Saw: []string{
			fmt.Sprintf("%d rounds of %d kept the number", kept, len(all)),
			fmt.Sprintf("the most that a set of ten jobs had was %d with the number %d, %d with %d, and %d with %d again", most[0], few, most[1], many, most[2], few),
		}}, nil
	},
}

const (
	// few and many are the numbers that a set of ten jobs announces.
	few, many = 2, 5
	// settles is how long nothing more has to come.
	settles = 30 * time.Second
)

// keep gives the most jobs that a set had with each number: few, then many, then
// few again. A set that was given fewer than its number says nothing of what GitHub
// does once it has them.
func keep(ctx context.Context, at place.Place) (most [3]int, err error) {
	l, err := listen(ctx, at)
	if err != nil {
		return most, err
	}
	defer func() { err = errors.Join(err, l.end(ctx)) }()
	batch, err := l.queue(ctx, 10, few)
	if err != nil {
		return most, err
	}
	defer func() { err = errors.Join(err, at.Cancel(ctx, batch)) }()
	for i, number := range []int{few, many, few} {
		if err := l.announce(ctx, number, told, func() bool { return max(l.most, len(l.given)) >= number }); err != nil {
			return most, err
		}
		if had := max(l.most, len(l.given)); had < number {
			return most, fmt.Errorf("%d jobs came in %s to a set that announced %d", had, told, number)
		}
		if err := l.announce(ctx, number, settles, never); err != nil {
			return most, err
		}
		most[i] = max(l.most, len(l.given))
	}
	return most, nil
}

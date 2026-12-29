// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"cmp"
	"math"
	"time"

	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// Seen is what a reading of the state found, all of it as it was at one moment.
type Seen struct {
	At      time.Time // of the reading, by the clock of who read
	Host    state.Host
	Loops   []state.Loop
	Sets    []state.ScaleSet // the retired ones too
	Runners []state.Runner   // those that are not over
	Images  []state.Image
}

// See reads the state in one look, so it finds no half of a change.
func See(v *state.View) (Seen, error) {
	s := Seen{At: time.Now().UTC()}
	var noHost, noLoops, noSets, noRunners, noImages error
	s.Host, noHost = v.Host()
	s.Loops, noLoops = v.Loops()
	s.Sets, noSets = v.ScaleSets()
	s.Runners, noRunners = v.Runners()
	s.Images, noImages = v.Images()
	// An error of SQLite ends the look, and those after it say only that.
	if err := cmp.Or(noHost, noLoops, noSets, noRunners, noImages); err != nil {
		return Seen{}, err
	}
	return s, nil
}

// Taken is what the runners have of the machine.
func (s Seen) Taken() runners.Resources { return runners.Taken(s.runners()) }

func (s Seen) runners() (all []runners.Runner) {
	for _, one := range s.Runners {
		all = append(all, runnerOf(one))
	}
	return all
}

// Stopped gives the loops that give no sign of life any more, or never gave one. It is the one rule of
// whether a controller is alive. A loop has stopped when another one gave a sign long after its last.
// With no new sign of any, all of them have, and only then: they write one after the other, so a state
// that refuses them would else look for a minute as if some went on.
//
// After a start it says what is so, that nobody has given a sign yet, so a health check needs a start
// period. A sign that is far ahead is old too: the clock was set back since, and a loop that goes on
// gives another one at once.
func Stopped(loops []state.Loop, now time.Time) (stopped []state.Loop) {
	age := func(one state.Loop) time.Duration { return now.Sub(one.LastHeartbeatAt).Abs() }
	youngest := time.Duration(math.MaxInt64)
	for _, one := range loops {
		youngest = min(youngest, age(one))
	}
	for _, one := range loops {
		if youngest >= state.Silence || age(one)-youngest >= state.Silence {
			stopped = append(stopped, one)
		}
	}
	return stopped
}

// words are the moments in which a controller wrote what it writes again and again.
func (s Seen) words() []time.Time {
	all := []time.Time{s.Host.ControllerHeardSince}
	for _, one := range s.Loops {
		all = append(all, one.LastHeartbeatAt)
	}
	return all
}

// lastWord is the last of them before the reading, or zero. One that is ahead of it says nothing: the
// clock was set back since.
func (s Seen) lastWord() (last time.Time) {
	for _, one := range s.words() {
		if !one.After(s.At) {
			last = later(last, one)
		}
	}
	return last
}

func later(one, other time.Time) time.Time {
	if one.After(other) {
		return one
	}
	return other
}

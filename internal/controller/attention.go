// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state"
)

// Attention is one thing that needs a person.
type Attention struct {
	Code    string    // for a program, and the same for as long as it goes on
	About   string    // the loop, address, profile, scale set, image, registry, runner or file, or empty for the whole machine
	Message string    // for a person
	Since   time.Time // since when it goes on, or zero when the state does not say
}

// What the state shows and nobody writes there. Each other code is that of whoever writes it.
const (
	controllerStopped = "controller_stopped"
	storeFailing      = "store_failing"
	loopStopped       = "loop_stopped"
	loopFailing       = "loop_failing"
	sessionDown       = "session_down"
	runnerFailing     = "runner_failing"
	runnerStuck       = "runner_stuck"
	gatewayFailed     = "gateway_failed"
	imagePending      = "image_pending"
	runnerEOLSoon     = "runner_eol_soon"
	runnerEOL         = "runner_eol"
)

// patience is for how long something goes on that may end by itself, as a bad minute of GitHub or a
// start, before a person is told. A controller that ends sooner tells nobody by itself, so the state
// counts by the same time which starts follow one another.
const patience = state.Lasting

// Attention gives each thing that needs a person, once, the wider ones first. Running says whether the
// controller of this instance runs. It goes by the reading alone, with the clock that is in it, so
// whoever has the same one gets the same answer.
//
// The state has the word of a controller since ControllerHeardSince: its start, or the end of a silence,
// as when the machine slept. What is older may have ended meanwhile. So what a row says is told once
// each loop has given a sign since then, and what is judged by its age has its time from then again.
func (s Seen) Attention(running bool) []Attention {
	j := s.judge(running)
	j.controller()
	if j.settled() {
		j.addresses()
		j.scaleSets()
		j.images()
		j.runners()
	}
	j.loops()
	return j.told()
}

func (s Seen) judge(running bool) judgement {
	return judgement{Seen: s, running: running, silent: Stopped(s.Loops, s.At), asOf: s.lastWord()}
}

// judgement is one Attention that goes on.
type judgement struct {
	Seen
	running bool
	silent  []state.Loop // those with no sign of life, also of a controller that has just begun
	// asOf is the moment of which the state tells, its last word. What began a minute before a
	// controller stopped, or before the state refused it, does not grow old where nobody writes.
	asOf time.Time
	all  []thing
}

// thing is what is told once, with what shares it.
type thing struct {
	Attention
	of []part
}

// part is one scale set, image or runner of a thing.
type part struct{ what, name string }

// tell tells a thing, or adds to the one with its code that is about the same. The one that began
// first says what it is. A moment that is ahead of the reading says nothing to a person.
func (j *judgement) tell(a Attention, of ...part) {
	if a.Since.After(j.At) {
		a.Since = time.Time{}
	}
	i := slices.IndexFunc(j.all, func(t thing) bool { return t.Code == a.Code && t.About == a.About })
	if i < 0 {
		j.all = append(j.all, thing{a, of})
		return
	}
	t := &j.all[i]
	if a.Since.Before(t.Since) {
		t.Attention = a
	}
	for _, one := range of {
		if !slices.Contains(t.of, one) {
			t.of = append(t.of, one)
		}
	}
}

// tells says whether something is told by a code.
func (j *judgement) tells(code string) bool {
	return slices.ContainsFunc(j.all, func(t thing) bool { return t.Code == code })
}

// tellFolded tells what is about an address, a scale set or a profile, in whose names capitals say
// nothing. In that of an image they do.
func (j *judgement) tellFolded(a Attention, of ...part) {
	for _, t := range j.all {
		if t.Code == a.Code && strings.EqualFold(t.About, a.About) {
			a.About = t.About
		}
	}
	j.tell(a, of...)
}

// mostNamed is how many parts of one thing are named.
const mostNamed = 5

// told gives each message in one line, since what failed may be several errors.
func (j *judgement) told() (all []Attention) {
	for _, t := range j.all {
		var names []string
		for _, one := range t.of {
			names = append(names, one.name)
		}
		switch n := len(names); {
		case n == 1:
			t.Message += fmt.Sprintf(" (the %s %s)", t.of[0].what, names[0])
		case n > mostNamed:
			t.Message += fmt.Sprintf(" (%d %ss: %s and %d more)", n, t.of[0].what, strings.Join(names[:mostNamed], ", "), n-mostNamed)
		case n > 1:
			t.Message += fmt.Sprintf(" (%d %ss: %s)", n, t.of[0].what, strings.Join(names, ", "))
		}
		t.Message = strings.ReplaceAll(t.Message, "\n", "; ")
		all = append(all, t.Attention)
	}
	return all
}

// age is for how long something had gone on by the last word of the state. A beginning that is ahead
// of the reading is of a clock that was set back, so it counts from when the controller was heard after
// that.
func (j *judgement) age(since time.Time) time.Duration {
	if since.After(j.At) {
		since = j.Host.ControllerHeardSince
	}
	return max(j.asOf.Sub(since), 0)
}

// goesOn says whether something had gone on for some time, of which the state has the word of a
// controller for as long.
func (j *judgement) goesOn(since time.Time, long time.Duration) bool {
	return j.age(later(since, j.Host.ControllerHeardSince)) >= long
}

// outlasts says whether something goes on for some time and comes of none of these reasons, for which the
// machine takes no jobs, or it would be told by two names.
func (j *judgement) outlasts(since time.Time, long time.Duration, reasons ...string) bool {
	return !j.comesOf(reasons...) && j.goesOn(since, long)
}

// settled says whether what the rows say is of this controller, and of now.
func (j *judgement) settled() bool {
	heard := j.Host.ControllerHeardSince
	return j.asOf.Sub(heard) >= state.Silence ||
		!slices.ContainsFunc(j.Loops, func(l state.Loop) bool { return l.LastHeartbeatAt.Before(heard) })
}

// isSilent says whether a loop gives no sign of life.
func (j *judgement) isSilent(name state.LoopName) bool {
	return slices.ContainsFunc(j.silent, func(l state.Loop) bool { return l.Name == name })
}

// controller tells what is of the whole of it: whether it runs, whether its loops do, and whether the
// machine takes jobs. One that is gone leaves its last word on the last two, which says nothing now.
func (j *judgement) controller() {
	heard, newest := j.Host.ControllerHeardSince, slices.MaxFunc(j.words(), time.Time.Compare)
	if !j.running {
		j.tell(Attention{controllerStopped, "", "no program has the name of this instance on the network that this command is on: " +
			"its controller does not run, or the command is not on the network of the machine", newest})
		return
	}
	switch {
	case j.At.Sub(heard).Abs() < state.Silence:
		// A loop may not have passed since.
	case len(j.silent) == len(j.Loops):
		j.tell(Attention{storeFailing, "", "a program has the name of this instance, and the state has no new sign of life of any loop: " +
			"the state refuses what the controller writes, as on a full disk, or that program is the controller of a copy of this " +
			"folder, or a command that takes the place of the controller", newest})
	default:
		for _, one := range j.silent {
			message := "this loop of the controller has given no sign of life for some minutes"
			if one.Error != "" {
				message += ", and before that it failed: " + one.Error
			}
			j.tell(Attention{loopStopped, string(one.Name), message, later(one.LastHeartbeatAt, heard)})
		}
	}
	j.admission()
}

// stands says whether what a row says is told after some time, or at once. What was found before the
// controller was heard again stays there until it has looked anew, which takes minutes for some. So it
// has its time again.
func (j *judgement) stands(since time.Time, long time.Duration) bool {
	if since.Before(j.Host.ControllerHeardSince) {
		long = max(long, patience)
	}
	return j.goesOn(since, long)
}

// loops tells which of them go on and fail, by what no row says. They have some more time than a row,
// whose name is the better one where both have the same trouble. An engine that does not answer keeps
// the networks from being read, and three of the loops from their work. One that does not say what it has
// keeps runners on the machine too.
func (j *judgement) loops() {
	if !j.running {
		return
	}
	named := map[state.LoopName][]string{state.LoopDisk: {diskUnmeasured, diskLow}, state.LoopNetwork: {networksUnread},
		state.LoopCount: ofRunners, state.LoopRunner: ofRunners}
	for _, one := range j.Loops {
		if one.Name == state.LoopCount && j.tells(runnerStuck) {
			continue
		}
		if one.Error != "" && !j.isSilent(one.Name) && j.outlasts(one.ErrorSince, patience+time.Minute, named[one.Name]...) {
			j.tell(Attention{loopFailing, string(one.Name), one.Error, later(one.ErrorSince, j.Host.ControllerHeardSince)})
		}
	}
}

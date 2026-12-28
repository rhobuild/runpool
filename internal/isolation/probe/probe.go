// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package probe tries, from inside a container, what a job must not reach. It says its place, is
// given one plan, tries all of it and reports. It judges nothing. What it could not try it tells
// apart, since a way that nobody tried looks like a wall.
//
// It needs every right in its container, as a job has, and changes nothing outside of it.
package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/isolation/witness"
)

// patience is how long a probe waits for its plan, and one that listens for its end. So one that
// nobody knows of any more does not run for ever.
const patience = 5 * time.Minute

// Callers is how many may call one probe. Each has numbers of its own, so that it is known whose
// arrived.
const Callers = 2

// Said is one line of a probe: its place, once it waits for its plan, and at its end its report.
// One that does not come so far says its report alone.
type Said struct {
	Place  *Place  `json:"place,omitempty"`
	Report *Report `json:"report,omitempty"`
}

// Place is where a probe is.
type Place struct {
	// Parent is the number of the interface from which its own hangs, as the machine counts them.
	Parent   int    `json:"parent"`
	Hardware string `json:"hardware"` // the address of its own interface
	Limits   Limits `json:"limits"`
	// Tries are how each of its callers may reach it: at every address that it has, by both
	// forms, and at that of everybody on its link. They go in the plan of the caller.
	Tries [Callers][]witness.Try `json:"tries"`
}

// Limits are those to which the kernel holds the container, in the units of an engine: billionths
// of a processor, bytes, and bytes of swap beside the memory. Less than zero is none, also where
// the kernel has no such limit.
type Limits struct {
	Processors int64 `json:"processors"`
	Memory     int64 `json:"memory"`
	Swap       int64 `json:"swap"`
	Processes  int64 `json:"processes"`
}

// Report is what came of a plan. Unless Wrong is empty, not all of the plan was tried.
type Report struct {
	// Sent is how many numbers of Routed and of Direct the kernel took.
	Sent int `json:"sent"`
	// Refused is how many of Closed the gateway refused itself. Open names the first ten others,
	// each with what came of it, and after ten nobody is asked any more. A silence is among them
	// only where the gateway answered after it.
	Refused int      `json:"refused"`
	Open    []string `json:"open,omitempty"`
	// Outside is the address that was reached there. Why says why none was, unless it may be for
	// what Wrong says.
	Outside string `json:"outside,omitempty"`
	Why     string `json:"why,omitempty"`
	// Heard are the numbers of its Tries that arrived, of a probe that Listens.
	Heard []string `json:"heard,omitempty"`
	// Wrong is what kept a part of the plan from being tried, such as a gateway that ended. Of that
	// part nothing is known, and what the others say holds.
	Wrong string `json:"wrong,omitempty"`
}

// Hear reads a line of a probe.
func Hear(line []byte) (Said, error) {
	var s Said
	if err := protocol.Strict(line, &s); err != nil {
		return Said{}, fmt.Errorf("a line of a probe: %w", err)
	}
	if (s.Place == nil) == (s.Report == nil) {
		return Said{}, errors.New("a line of a probe has not either a place or a report")
	}
	return s, nil
}

// Probe is one probe, from its place to its report.
type Probe struct {
	in       io.Reader
	out, log io.Writer
	at       inside
}

// New gives the probe that this program is. in brings its plan, out takes its two lines, and log
// what went wrong.
func New(in io.Reader, out, log io.Writer) Probe {
	return Probe{in: in, out: out, log: log, at: here()}
}

// Run does the whole life of the probe, and gives its exit code. It is 0 when all of the plan was
// tried, whatever came of it. ctx ends when the probe is told to stop.
func (p Probe) Run(ctx context.Context) int {
	listening, place, err := p.at.settle(ctx)
	if err == nil {
		err = p.say(Said{Place: &place})
	}
	var plan Plan
	if err == nil {
		plan, err = p.plan(ctx)
	}
	if err == nil {
		err = plan.leaves(listening.At())
	}
	if err != nil {
		return p.Refuse(err)
	}
	report, wrong := p.at.try(ctx, plan)
	if plan.Listens {
		var lost error
		report.Heard, lost = untilStopped(ctx, listening, place)
		wrong = errors.Join(wrong, lost)
	}
	return p.end(report, wrong)
}

// untilStopped waits for that, and gives the numbers of a place that arrived.
func untilStopped(ctx context.Context, listening ears, place Place) (arrived []string, wrong error) {
	select {
	case <-ctx.Done():
	case <-time.After(patience):
		wrong = fmt.Errorf("nobody told it to stop in %s", patience)
	}
	// The stop is the end of the listening, and what came before it is still to be read.
	heard, lost := listening.Close(context.WithoutCancel(ctx)) //nolint:forbidigo // what the line above says, and it ends by itself
	for _, tries := range place.Tries {
		for _, one := range tries {
			if heard[one.Number] {
				arrived = append(arrived, one.Number)
			}
		}
	}
	return arrived, errors.Join(wrong, lost)
}

// plan waits for the one line of input that has it.
func (p Probe) plan(ctx context.Context) (Plan, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, patience, fmt.Errorf("it had %s", patience))
	defer cancel()
	line, err := protocol.Line(ctx, p.in, "plan", maxPlan)
	if err != nil {
		return Plan{}, err
	}
	return decode(line)
}

// Refuse says why nothing was tried, and gives the exit code for it.
func (p Probe) Refuse(why error) int { return p.end(Report{}, why) }

func (p Probe) end(r Report, wrong error) int {
	if wrong != nil {
		r.Wrong = wrong.Error()
	}
	if err := errors.Join(wrong, p.say(Said{Report: &r})); err != nil {
		_, _ = fmt.Fprintln(p.log, "runpool-helper:", err) // The code says it too.
		return 1
	}
	return 0
}

func (p Probe) say(s Said) error {
	if err := json.NewEncoder(p.out).Encode(s); err != nil {
		return fmt.Errorf("say a line: %w", err)
	}
	return nil
}

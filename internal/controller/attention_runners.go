// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/state"
)

// runners tells which of them have no network, and which ones should have left the machine. A job goes
// on without its controller, and nobody else takes away what is over.
func (j *judgement) runners() {
	for _, one := range j.Runners {
		// Such a gateway has some time to take the networks that the machine has now, and is ended after
		// it. What is told is that it is gone, or that it could not be ended.
		if one.GatewayError != "" && one.State != state.RunnerFinished && one.State != state.RunnerRemoved &&
			(strings.HasPrefix(one.GatewayError, alone) || j.goesOn(one.GatewayErrorSince, bears)) {
			j.tell(Attention{gatewayFailed, one.Name, one.GatewayError, one.GatewayErrorSince})
		}
	}
	for _, one := range j.Runners {
		if due := j.leaves(one); j.running && !due.IsZero() && j.outlasts(due, patience, ofRunners...) {
			j.tell(Attention{runnerStuck, "", "what should have left this machine by now keeps its place there, so fewer jobs run, and the log says why", due},
				part{"runner", one.Name})
		}
	}
}

// leaves is since when a runner should be on its way out of the machine, or zero while it may stay.
func (j *judgement) leaves(one state.Runner) time.Time {
	switch one.State {
	case state.RunnerFinished:
		return one.FinishedAt
	case state.RunnerRegistered:
		if at := runnerOf(one).StopsAt(); !at.After(j.At) {
			return at
		}
	case state.RunnerCreating, state.RunnerProvisioned:
		if one.ScaleSetID != 0 { // Who checks an image says himself for how long.
			return one.CreatedAt
		}
	case state.RunnerRemoved: // Only GitHub may still have it.
	}
	return time.Time{}
}

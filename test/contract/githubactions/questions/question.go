// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package questions asks a GitHub what Runpool rests on and GitHub documents
// nowhere. The real one is asked by hand and measures. The simulated one is
// asked on every change, and has to give the same answer.
package questions

import (
	"context"
	"fmt"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

// Question is one thing that is asked, in as many rounds as it takes to judge it.
type Question struct {
	Name string
	// Asks is what has to hold, with its limit, and Else what Runpool does when
	// it does not.
	Asks, Else string
	// Whole is the rounds of an answer that decides, and Short those that only
	// show that the answer has not changed. With no short one it is only asked whole.
	Whole, Short int
	// Lanes is how many of its rounds go at once, and is a part of Lanes. A question
	// that takes them all is asked alone.
	Lanes int
	ask   func(ctx context.Context, at place.Place, rounds, lanes int) (Answer, error)
}

// Ask gives the answer of a GitHub after so many rounds.
func (q Question) Ask(ctx context.Context, at place.Place, rounds int) (Answer, error) {
	if rounds < 1 || q.Lanes < 1 || q.Lanes > Lanes {
		return Answer{}, fmt.Errorf("%s was asked for in %d rounds, %d at once; it takes one, and no more than %d go at once", q.Name, rounds, q.Lanes, Lanes)
	}
	return q.ask(ctx, at, rounds, q.Lanes)
}

// Answer is what a GitHub did. One that does not hold is an answer too.
type Answer struct {
	Holds bool
	// Saw has the figures, and no name of anything.
	Saw []string
	// Amiss is what went wrong beside the answer: why each lost round gave nothing, what
	// GitHub said of a thing that it refused, and what it would not end after a round. It
	// may tell names.
	Amiss []error
}

// All is every question, in the order in which they begin.
var All = []Question{readingAtZero, raiseDelivers, numberIsKept,
	labelsChooseTheSet, labelBeforeItsSet, groupAndLabel, oneWordAtTwoLevels, aWordOfGitHub, formsOfALabel}

// Lanes is how many rounds go at once, of all the questions that are asked side by
// side. Each has scale sets of its own, and all wait for the same turns at the REST
// API: with more of them, a run would not be seen to have its jobs in time.
const Lanes = 10

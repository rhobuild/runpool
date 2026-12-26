// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package questions asks a GitHub what Runpool rests on and GitHub documents
// nowhere. The real one is asked by hand and measures. The simulated one is
// asked on every change, and has to give the same answer.
package questions

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

// Question is one thing that is asked, in as many rounds as it takes to judge it.
type Question struct {
	Name string
	// Asks is what has to hold, with its limit, and Else what Runpool does when
	// it does not.
	Asks, Else string
	// Whole is the rounds of an answer that decides, and Short those that only
	// show that the answer has not changed.
	Whole, Short int
	Ask          func(ctx context.Context, at place.Place, rounds int) (Answer, error)
}

// Answer is what a GitHub did. One that does not hold is an answer too.
type Answer struct {
	Holds bool
	// Saw has the figures, and no name of anything.
	Saw []string
}

// All is every question, in the order in which they are asked.
var All = []Question{readingAtZero, raiseDelivers, numberIsKept}

// lanes is how many rounds are asked at once. Each has a scale set of its own.
const lanes = 10

// judged asks round after round until it has as many as it needs. GitHub refuses
// a call now and then, and a round that lost one says nothing. When more than one
// in five are lost, there is no answer: those that are left would pass for all.
func judged[T any](ctx context.Context, rounds int, round func(ctx context.Context, number int) (T, error)) ([]T, error) {
	type result struct {
		one T
		err error
	}
	var all []T
	var lost []error
	for asked := 0; len(all) < rounds; {
		wave := make([]result, min(lanes, rounds-len(all)))
		var group sync.WaitGroup
		for i := range wave {
			group.Go(func() { wave[i].one, wave[i].err = round(ctx, asked+i) })
		}
		group.Wait()
		asked += len(wave)
		for _, r := range wave {
			if r.err != nil {
				lost = append(lost, r.err)
			} else {
				all = append(all, r.one)
			}
		}
		if len(lost) > 0 && (ctx.Err() != nil || len(lost) > (rounds+4)/5) {
			return nil, fmt.Errorf("%d of %d rounds gave nothing to judge: %w", len(lost), asked, errors.Join(lost...))
		}
	}
	return all, nil
}

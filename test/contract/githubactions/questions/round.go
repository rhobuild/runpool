// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package questions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/place"
)

// round is one asking of a question: the place, and what has to be ended there.
type round struct {
	place.Place
	number int // from 0
	ends   []func(context.Context) error
	amiss  []error
}

// later has a thing ended once the round is over. What GitHub refuses then takes nothing
// from what the round saw.
func (r *round) later(end func(context.Context) error) { r.ends = append(r.ends, end) }

// over ends all that the round began, the last thing first.
func (r *round) over(ctx context.Context) {
	for _, end := range slices.Backward(r.ends) {
		if err := end(ctx); err != nil {
			r.amiss = append(r.amiss, fmt.Errorf("a round could not end what it had begun: %w", err))
		}
	}
}

// despite is the error of a round, which loses it, unless the round had seen a wrong thing
// before. No later call makes that right, and with the round lost nobody would know.
func (r *round) despite(err error, wrong bool) error {
	if err == nil || !wrong {
		return err
	}
	r.amiss = append(r.amiss, fmt.Errorf("a round that had seen a wrong thing was cut short: %w", err))
	return nil
}

// judged asks round after round until it has as many as it needs, and judges them. GitHub
// refuses a call now and then, and a round that lost one says nothing. When more than one
// in five are lost, there is no yes: those that are left would pass for all.
func judged[T any](ctx context.Context, at place.Place, rounds, lanes int,
	ask func(ctx context.Context, r *round) (T, error), judge func(all []T) Answer) (Answer, error) {
	type result struct {
		round
		saw T
		err error
	}
	var all []T
	var lost, amiss []error
	asked := 0
	for len(all) < rounds {
		wave := make([]result, min(lanes, rounds-len(all)))
		var group sync.WaitGroup
		for i := range wave {
			one := &wave[i]
			one.round = round{Place: at, number: asked + i}
			group.Go(func() {
				one.saw, one.err = ask(ctx, &one.round)
				one.over(ctx)
			})
		}
		group.Wait()
		asked += len(wave)
		for _, one := range wave {
			amiss = append(amiss, one.amiss...)
			if one.err != nil {
				lost = append(lost, fmt.Errorf("a round was lost: %w", one.err))
			} else {
				all = append(all, one.saw)
			}
		}
		if len(lost) > (rounds+4)/5 {
			if !judge(all).Holds {
				break // no other round makes right what went wrong in these
			}
			return Answer{}, fmt.Errorf("%d of %d rounds gave nothing to judge: %w", len(lost), asked, errors.Join(append(lost, amiss...)...))
		}
	}
	answer := judge(all)
	if len(lost) > 0 {
		answer.Saw = append(answer.Saw, fmt.Sprintf("%d of %d rounds gave nothing to judge", len(lost), asked))
	}
	answer.Amiss = append(lost, amiss...)
	return answer, nil
}

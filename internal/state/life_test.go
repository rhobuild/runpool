// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package state

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// The steps of the runner of a row.
func readies(id int64) func(*Tx) error { return func(tx *Tx) error { return tx.RunnerReady(id) } }
func says(id int64) func(*Tx) error    { return func(tx *Tx) error { return tx.RunnerBusy(id) } }
func goes(id int64) func(*Tx) error    { return func(tx *Tx) error { return tx.RunnerGone(id) } }
func leaves(id int64) func(*Tx) error  { return func(tx *Tx) error { return tx.RunnerLeft(id) } }

func orders(id int64) func(*Tx) error {
	return func(tx *Tx) error { return tx.RunnerOrdered(id, id+100, tx.now.Add(8*time.Hour)) }
}

func ends(id int64, end End) func(*Tx) error {
	return func(tx *Tx) error { return tx.RunnerEnded(id, end) }
}

// works brings a new runner to have its order.
func works(name string, id int64) func(*Tx) error {
	return inOrder(starts(forJob(name)), readies(id), orders(id))
}

// TestALifeHasNoOtherSteps: each step from each state, in a change that goes on
// after a refusal, so what a step wrote before it was refused would stay.
func TestALifeHasNoOtherSteps(t *testing.T) {
	inBubble(t, func(t bubble) {
		const none, refused RunnerState = "not there", ""
		life := []RunnerState{none, RunnerCreating, RunnerReady, RunnerOrdered, RunnerEnded, RunnerGone}
		steps := []func(*Tx) error{starts(forJob("a runner")), readies(1), orders(1), ends(1, End{}), goes(1)}
		stores := make([]*Store, len(life))
		for i := range life {
			stores[i] = serving(t.T)
			update(t.T, stores[i], inOrder(steps[:i]...))
		}
		t.pass(time.Minute) // a step that writes is seen by its moment
		undone := errors.New("the step was good")
		living := [5]RunnerState{RunnerCreating, RunnerReady, RunnerOrdered, refused, refused}
		every := [5]RunnerState(life[1:])
		for name, step := range map[string]struct {
			do   func(*Tx) error
			then [5]RunnerState // from each state in their order, where refused is no step
			same RunnerState    // where it is already, so nothing changes
		}{
			"ready":          {readies(1), [5]RunnerState{RunnerReady, RunnerReady, refused, refused, refused}, RunnerReady},
			"ordered":        {orders(1), [5]RunnerState{refused, RunnerOrdered, refused, refused, refused}, none},
			"ended":          {ends(1, End{}), [5]RunnerState{RunnerEnded, RunnerEnded, RunnerEnded, RunnerEnded, refused}, RunnerEnded},
			"gone":           {goes(1), [5]RunnerState{refused, refused, refused, RunnerGone, RunnerGone}, RunnerGone},
			"busy":           {says(1), [5]RunnerState{refused, refused, RunnerOrdered, refused, refused}, none},
			"left":           {leaves(1), [5]RunnerState{refused, refused, RunnerOrdered, RunnerEnded, RunnerGone}, none},
			"gateway failed": {func(tx *Tx) error { return tx.GatewayFailed(1, "no answer") }, living, none},
			"gateway mended": {func(tx *Tx) error { return tx.GatewayMended(1) }, living, none},
			"job started":    {func(tx *Tx) error { return tx.JobStarted("a runner", Job{Run: 1}) }, every, none},
			"job completed":  {completes("a runner", Job{Run: 1}), every, none},
		} {
			for i, state := range life {
				before, want, then := runners(t.T, stores[i]), ErrNotFound, none
				if state != none {
					want, then = nil, step.then[i-1]
					if then == refused {
						want = ErrWrongState
					}
				}
				var got error
				var after []Runner
				err := stores[i].Update(t.Context(), func(tx *Tx) (err error) {
					if got = step.do(tx); got != nil {
						return nil
					}
					if after, err = tx.Runners(); err != nil {
						return err
					}
					return undone // the next step has the store as it was
				})
				what := fmt.Sprintf("%s, of one that is %s", name, state)
				if !errors.Is(got, want) || err != nil && !errors.Is(err, undone) {
					t.Errorf("%s: %v, and its change %v; want %v", what, got, err, want)
				} else if got == nil && after[0].State != then {
					t.Errorf("%s: it is %s; want %s", what, after[0].State, then)
				}
				if got == nil && state == step.same {
					same(t.T, what, after, before)
				}
				same(t.T, what+", and what stays", runners(t.T, stores[i]), before)
			}
		}
	})
}

// TestWhatIsSeenAgainKeepsItsMoment: a look of each minute sees what another one
// saw, and may know less of it.
func TestWhatIsSeenAgainKeepsItsMoment(t *testing.T) {
	inBubble(t, func(t bubble) {
		s, code := serving(t.T), 0
		update(t.T, s, starts(forJob("a runner")))
		for i, step := range [][2]func(*Tx) error{
			{readies(1), readies(1)},
			{inOrder(orders(1), says(1)), says(1)},
			{leaves(1), leaves(1)},
			{ends(1, End{Exit: &code, Outcome: "job_timeout"}), ends(1, End{NoJob: true})},
			{goes(1), goes(1)},
		} {
			t.pass(time.Minute)
			update(t.T, s, step[0])
			before := keptRunner(t.T, s, 1)
			t.pass(time.Minute)
			update(t.T, s, step[1])
			same(t.T, fmt.Sprintf("the step %d", i), keptRunner(t.T, s, 1), before)
		}
	})
}

// TestOnlyAnOrderSettlesLater: GitHub names no runner that had no order, so what
// waited for its word would count it for a minute, and keep its row for ever.
func TestOnlyAnOrderSettlesLater(t *testing.T) {
	for name, one := range map[string]struct {
		runner        NewRunner
		steps         []func(*Tx) error
		end           End
		settles, left bool
	}{
		"a proof that was being made": {runner: forProof("a runner"), settles: true, left: true},
		"a proof that was ready":      {runner: forProof("a runner"), steps: []func(*Tx) error{readies(1)}, settles: true, left: true},
		"one that was being made":     {runner: forJob("a runner"), settles: true, left: true},
		// The answer that had its number may have been lost.
		"one that was ready":                {runner: forJob("a runner"), steps: []func(*Tx) error{readies(1)}, settles: true},
		"one with an order":                 {runner: forJob("a runner"), steps: []func(*Tx) error{readies(1), orders(1)}},
		"one that was heard to have no job": {runner: forJob("a runner"), steps: []func(*Tx) error{readies(1), orders(1)}, end: End{NoJob: true}, settles: true},
		"one that said that it has a job":   {runner: forJob("a runner"), steps: []func(*Tx) error{readies(1), orders(1), says(1)}, end: End{NoJob: true}},
		"one that GitHub said that has a job": {runner: forJob("a runner"), end: End{NoJob: true},
			steps: []func(*Tx) error{readies(1), orders(1), func(tx *Tx) error { return tx.JobStarted("a runner", Job{Name: "short"}) }}},
	} {
		s := serving(t)
		update(t, s, inOrder(append([]func(*Tx) error{starts(one.runner)}, one.steps...)...))
		update(t, s, ends(1, one.end))
		have := keptRunner(t, s, 1)
		if have.Settled.IsZero() == one.settles || have.Left.IsZero() == one.left {
			t.Errorf("%s: it settled at %s and left at %s", name, have.Settled, have.Left)
		}
		if one.settles && have.Settled != have.Ended || one.left && have.Left != have.Ended {
			t.Errorf("%s: it ended at %s, settled at %s and left at %s", name, have.Ended, have.Settled, have.Left)
		}
	}
}

// TestAnOrderLeavesOnce, for a runner that GitHub has, and with an end: nothing
// but its deadline ends a job that never does.
func TestAnOrderLeavesOnce(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := serving(t.T)
		update(t.T, s, inOrder(starts(forJob("a runner")), readies(1), starts(forProof("a proof")), readies(2)))
		refuses := func(why string, id, number int64, deadline time.Time) {
			t.Helper()
			before := runners(t.T, s)
			update(t.T, s, func(tx *Tx) error { // the change goes on
				if tx.RunnerOrdered(id, number, deadline) == nil {
					t.Errorf("%s: it was kept", why)
				}
				return nil
			})
			same(t.T, why, runners(t.T, s), before)
		}
		later := now().Add(time.Hour)
		refuses("no number", 1, 0, later)
		refuses("less than none", 1, -1, later)
		refuses("no deadline", 1, 9, time.Time{})
		refuses("a deadline that is now", 1, 9, now())
		refuses("a proof", 2, 9, later)
		update(t.T, s, orders(1))
		refuses("a second order", 1, 9, later)
	})
}

// TestAGatewayThatFailsSaysSinceWhen, or a controller that starts again would
// give it its ten minutes once more.
func TestAGatewayThatFailsSaysSinceWhen(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := serving(t.T)
		update(t.T, s, inOrder(works("a runner", 1), works("another", 2)))
		other := runners(t.T, s)[1]
		fails := func(why string, since time.Time) {
			t.Helper()
			update(t.T, s, func(tx *Tx) error { return tx.GatewayFailed(1, why) })
			if have := runners(t.T, s)[0]; have.GatewayError != why || have.GatewaySince != since {
				t.Errorf("it says %q since %s; want %q since %s", have.GatewayError, have.GatewaySince, why, since)
			}
			t.pass(time.Minute)
		}
		before, began := runners(t.T, s)[0], now()
		fails("no answer", began)
		fails("another error", began)
		update(t.T, s, func(tx *Tx) error { return tx.GatewayMended(1) })
		same(t.T, "once it is mended", runners(t.T, s)[0], before)
		fails("no answer", now())
		same(t.T, "the other runner", runners(t.T, s)[1], other)
		if err := s.Update(t.Context(), func(tx *Tx) error { return tx.GatewayFailed(1, "") }); err == nil {
			t.Error("a failure with no reason was kept")
		}
	})
}

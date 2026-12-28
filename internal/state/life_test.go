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
func provisions(id int64) func(*Tx) error {
	return func(tx *Tx) error { return tx.MarkRunnerProvisioned(id) }
}
func says(id int64) func(*Tx) error {
	return func(tx *Tx) error { return tx.RecordRunnerBusy(id, tx.now) }
}
func removes(id int64) func(*Tx) error { return func(tx *Tx) error { return tx.MarkRunnerRemoved(id) } }
func isAbsent(id int64) func(*Tx) error {
	return func(tx *Tx) error { return tx.RecordRunnerAbsent(id) }
}

func registers(id int64) func(*Tx) error {
	return func(tx *Tx) error { return tx.MarkRunnerRegistered(id, id+100, tx.now.Add(8*time.Hour)) }
}

func finishes(id int64, end End) func(*Tx) error {
	return func(tx *Tx) error { return tx.MarkRunnerFinished(id, end) }
}

// works brings a new runner to be registered.
func works(name string, id int64) func(*Tx) error {
	return inOrder(starts(forJob(name)), provisions(id), registers(id))
}

// TestALifeHasNoOtherSteps: each step from each state, in a change that goes on
// after a refusal, so what a step wrote before it was refused would stay.
func TestALifeHasNoOtherSteps(t *testing.T) {
	inBubble(t, func(t bubble) {
		const none, refused RunnerState = "not there", ""
		life := []RunnerState{none, RunnerCreating, RunnerProvisioned, RunnerRegistered, RunnerFinished, RunnerRemoved}
		steps := []func(*Tx) error{starts(forJob("a runner")), provisions(1), registers(1), finishes(1, End{}), removes(1)}
		stores := make([]*Store, len(life))
		for i := range life {
			stores[i] = serving(t.T)
			update(t.T, stores[i], inOrder(steps[:i]...))
		}
		t.pass(time.Minute) // a step that writes is seen by its moment
		undone := errors.New("the step was good")
		living := [5]RunnerState{RunnerCreating, RunnerProvisioned, RunnerRegistered, refused, refused}
		every := [5]RunnerState(life[1:])
		for name, step := range map[string]struct {
			do   func(*Tx) error
			then [5]RunnerState // from each state in their order, where refused is no step
			same RunnerState    // where it is already, so nothing changes
		}{
			"provisioned":     {provisions(1), [5]RunnerState{RunnerProvisioned, RunnerProvisioned, refused, refused, refused}, RunnerProvisioned},
			"registered":      {registers(1), [5]RunnerState{refused, RunnerRegistered, refused, refused, refused}, none},
			"finished":        {finishes(1, End{}), [5]RunnerState{RunnerFinished, RunnerFinished, RunnerFinished, RunnerFinished, refused}, RunnerFinished},
			"removed":         {removes(1), [5]RunnerState{refused, refused, refused, RunnerRemoved, RunnerRemoved}, RunnerRemoved},
			"busy":            {says(1), [5]RunnerState{refused, refused, RunnerRegistered, refused, refused}, none},
			"absent":          {isAbsent(1), [5]RunnerState{refused, refused, RunnerRegistered, RunnerFinished, RunnerRemoved}, none},
			"gateway error":   {func(tx *Tx) error { return tx.SetGatewayError(1, "no answer", now()) }, living, none},
			"gateway cleared": {func(tx *Tx) error { return tx.ClearGatewayError(1) }, living, none},
			"job started":     {func(tx *Tx) error { return tx.RecordJobStarted(1, "a runner", Job{RunID: 1}) }, every, none},
			"job completed":   {completes("a runner", Job{RunID: 1}), every, none},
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
			{provisions(1), provisions(1)},
			{inOrder(registers(1), says(1)), says(1)},
			{isAbsent(1), isAbsent(1)},
			{finishes(1, End{ExitCode: &code, StopReason: "job_timeout"}), finishes(1, End{NoJob: true})},
			{removes(1), removes(1)},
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

// TestOnlyARegisteredRunnerMayStillBeCounted: GitHub names the job of no other
// runner, so what waited for its word would count it for a minute, and keep its row
// for ever.
func TestOnlyARegisteredRunnerMayStillBeCounted(t *testing.T) {
	for name, one := range map[string]struct {
		runner    NewRunner
		steps     []func(*Tx) error
		end       End
		uncounted bool
		absent    bool
	}{
		"a probe that was being made":  {runner: forProbe("a runner"), uncounted: true, absent: true},
		"a probe that was provisioned": {runner: forProbe("a runner"), steps: []func(*Tx) error{provisions(1)}, uncounted: true, absent: true},
		"one that was being made":      {runner: forJob("a runner"), uncounted: true, absent: true},
		// The answer that had its id may have been lost.
		"one that was provisioned":          {runner: forJob("a runner"), steps: []func(*Tx) error{provisions(1)}, uncounted: true},
		"one that is registered":            {runner: forJob("a runner"), steps: []func(*Tx) error{provisions(1), registers(1)}},
		"one that was heard to have no job": {runner: forJob("a runner"), steps: []func(*Tx) error{provisions(1), registers(1)}, end: End{NoJob: true}, uncounted: true},
		"one that said that it has a job":   {runner: forJob("a runner"), steps: []func(*Tx) error{provisions(1), registers(1), says(1)}, end: End{NoJob: true}},
		"one that GitHub said that has a job": {runner: forJob("a runner"), end: End{NoJob: true},
			steps: []func(*Tx) error{provisions(1), registers(1), func(tx *Tx) error { return tx.RecordJobStarted(1, "a runner", Job{Name: "short"}) }}},
	} {
		s := serving(t)
		update(t, s, inOrder(append([]func(*Tx) error{starts(one.runner)}, one.steps...)...))
		one.end.At = time.Now().Add(-time.Minute) // It is told late, and each moment is that of its end.
		update(t, s, finishes(1, one.end))
		have := keptRunner(t, s, 1)
		uncounted, absent := have.AbsentFromAssignedJobsSince, have.AbsentAtGitHubSince
		if uncounted.IsZero() == one.uncounted || absent.IsZero() == one.absent {
			t.Errorf("%s: its job is counted no more since %s, and it is absent at GitHub since %s", name, uncounted, absent)
		}
		if one.uncounted && uncounted != have.FinishedAt || one.absent && absent != have.FinishedAt {
			t.Errorf("%s: it finished at %s, its job is counted no more since %s, and it is absent at GitHub since %s",
				name, have.FinishedAt, uncounted, absent)
		}
	}
}

// TestARunnerIsRegisteredOnce, when GitHub has it, and with a moment at which it is
// stopped: nothing else ends a job that never does.
func TestARunnerIsRegisteredOnce(t *testing.T) {
	inBubble(t, func(t bubble) {
		s := serving(t.T)
		update(t.T, s, inOrder(starts(forJob("a runner")), provisions(1), starts(forProbe("a probe")), provisions(2)))
		refuses := func(why string, id, githubID int64, stopDue time.Time) {
			t.Helper()
			before := runners(t.T, s)
			update(t.T, s, func(tx *Tx) error { // the change goes on
				if tx.MarkRunnerRegistered(id, githubID, stopDue) == nil {
					t.Errorf("%s: it was kept", why)
				}
				return nil
			})
			same(t.T, why, runners(t.T, s), before)
		}
		later := now().Add(time.Hour)
		refuses("no id", 1, 0, later)
		refuses("less than none", 1, -1, later)
		refuses("no stop", 1, 9, time.Time{})
		refuses("a stop that is due now", 1, 9, now())
		refuses("a probe", 2, 9, later)
		update(t.T, s, registers(1))
		refuses("a second time", 1, 9, later)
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
			update(t.T, s, func(tx *Tx) error { return tx.SetGatewayError(1, why, since) })
			if have := runners(t.T, s)[0]; have.GatewayError != why || have.GatewayErrorSince != since {
				t.Errorf("it says %q since %s; want %q since %s", have.GatewayError, have.GatewayErrorSince, why, since)
			}
			t.pass(time.Minute)
		}
		before, began := runners(t.T, s)[0], now()
		fails("no answer", began.Add(-time.Minute)) // It is known later than it began.
		fails("another error", began)
		update(t.T, s, func(tx *Tx) error { return tx.ClearGatewayError(1) })
		same(t.T, "once it is cleared", runners(t.T, s)[0], before)
		fails("no answer", now())
		same(t.T, "the other runner", runners(t.T, s)[1], other)
		for why, since := range map[string]time.Time{"": now(), "no answer": {}} {
			if err := s.Update(t.Context(), func(tx *Tx) error { return tx.SetGatewayError(1, why, since) }); err == nil || code(err) != 0 {
				t.Errorf("a failure with the reason %q since %s: %v; want it refused before SQLite does", why, since, err)
			}
		}
	})
}

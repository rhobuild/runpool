// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions_test

import (
	"context"
	"testing"
	"time"
)

const (
	// lapses is how long after an assignment GitHub cancels it when no runner
	// takes its job, and margin how far from that it may be.
	lapses = 5 * time.Minute
	margin = time.Minute
	// patience is how long the job may take to come back, once by itself and
	// once after another job was queued.
	patience = 2 * time.Minute
)

// lapse follows the job of one assignment that no runner takes.
type lapse struct {
	*identityFixture
	given   observedJob
	givenAt time.Time

	// Each is nil until GitHub tells of it.
	cancelled, returned     *observedJob
	cancelledAt, returnedAt time.Time
}

// lapseEvidence is what became of that job.
type lapseEvidence struct {
	CancelledAfter string `json:"cancelled_after"`
	// ReturnedIn is the step in which the job came back, and is empty when it
	// did not. ReturnedAfter counts from the cancellation, and IntoStep from the
	// beginning of the step.
	ReturnedIn    string `json:"returned_in"`
	ReturnedAfter string `json:"returned_after"`
	IntoStep      string `json:"into_step"`
	// Tried has each step in which it did not come back, with how GitHub said
	// then that the run stands.
	Tried map[string]string `json:"tried,omitempty"`
}

// TestLapsedAssignmentIsCancelledAndRequeued holds what GitHub does with an
// assignment that no runner takes: about five minutes later it cancels it, and
// tells the set so. Runpool may leave a job without a runner, and counts on it
// to come back. When it does is not sure: GitHub may put it aside until
// something else happens. So the test tells in which step the job came back,
// and fails when it did not.
//
// It is slow by nature: it waits for GitHub's own timer. All of its waits
// together end within 19 minutes.
func TestLapsedAssignmentIsCancelledAndRequeued(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Minute)
	defer cancel()
	f := newIdentityFixture(t, ctx)
	// The other job is queued late, so what it needs is looked at first.
	verifyOrganizationProbeFixtures(t, ctx, f.api, f.repo)
	f.dispatch(t, ctx)

	given := f.awaitAssignments(t, ctx, 5*time.Minute)[0]
	l := &lapse{identityFixture: f, given: given, givenAt: time.Now()}
	// Accepted and never served, which is what makes GitHub take it back.
	f.acknowledge(t, ctx, given.MessageID)

	l.awaitCancellation(t, ctx)
	l.awaitReturn(t, ctx)
}

// awaitCancellation holds what is sure of an assignment that nobody takes.
func (l *lapse) awaitCancellation(t *testing.T, ctx context.Context) {
	t.Helper()
	if !l.follow(t, ctx, 1, lapses+margin, func() bool { return l.cancelled != nil }) {
		t.Fatalf("no runner took the job %s, and %s later its assignment was not cancelled: %s",
			l.given.JobID, time.Since(l.givenAt).Round(time.Second), l.standing(ctx))
	}
	took := l.cancelledAt.Sub(l.givenAt).Round(time.Millisecond)
	l.evidence.Lapse = &lapseEvidence{CancelledAfter: took.String(), Tried: map[string]string{}}
	t.Logf("the assignment was cancelled after %s, with the result %q and the end %s",
		took, l.cancelled.Result, l.cancelled.FinishTime.Format(time.RFC3339Nano))
	if l.cancelled.Result != "canceled" {
		t.Fatalf("the assignment that nobody took ended as %q; want canceled", l.cancelled.Result)
	}
	if (took - lapses).Abs() > margin {
		t.Fatalf("the assignment was cancelled after %s; want about %s", took, lapses)
	}
}

// awaitReturn tries what may bring the job back. Each step changes one thing
// and leaves the ones before as they are. The step alone names no cause, since
// the job may also come by itself, only later. One that comes within seconds of
// a step points to it, so both times are told.
func (l *lapse) awaitReturn(t *testing.T, ctx context.Context) {
	t.Helper()
	began, stood := l.cancelledAt, ""
	for _, step := range []struct {
		name string
		back func(*testing.T, context.Context) bool
	}{
		{"one place", l.backWithOnePlace},
		{"a second place", l.backWithAPlaceMore},
		{"another job", l.backWithAnotherJob},
	} {
		if step.back(t, ctx) {
			after := l.returnedAt.Sub(l.cancelledAt).Round(time.Millisecond)
			into := l.returnedAt.Sub(began).Round(time.Millisecond)
			l.evidence.Lapse.ReturnedIn = step.name
			l.evidence.Lapse.ReturnedAfter, l.evidence.Lapse.IntoStep = after.String(), into.String()
			t.Logf("the job came back %s after its cancellation, %s into the step with %s: %s -> %s",
				after, into, step.name, l.given.JobID, l.returned.JobID)
			return
		}
		stood = l.standing(ctx)
		l.evidence.Lapse.Tried[step.name] = stood
		t.Logf("the job did not come back in the step with %s: %s", step.name, stood)
		began = time.Now()
	}
	t.Fatalf("the job did not come back in the %s since its assignment was cancelled: %s",
		time.Since(l.cancelledAt).Round(time.Second), stood)
}

func (l *lapse) isBack() bool { return l.returned != nil }

func (l *lapse) backWithOnePlace(t *testing.T, ctx context.Context) bool {
	t.Helper()
	return l.follow(t, ctx, 1, patience, l.isBack)
}

// backWithAPlaceMore announces two places in place of one, for two polls.
func (l *lapse) backWithAPlaceMore(t *testing.T, ctx context.Context) bool {
	t.Helper()
	for range 2 {
		if !l.isBack() {
			l.poll(t, ctx, 2)
		}
	}
	return l.isBack()
}

// backWithAnotherJob queues a job in the same repository, for a label that no
// set has, so that no set is given it.
func (l *lapse) backWithAnotherJob(t *testing.T, ctx context.Context) bool {
	t.Helper()
	run := dispatchOrganizationProbe(t, ctx, l.api, l.repo, "runpool-nobody-"+randomHex(t, 5))
	t.Cleanup(func() { cancelProbeRun(t, l.api, l.repo, run) })
	return l.follow(t, ctx, 2, patience, l.isBack)
}

// follow polls until GitHub has told what is waited for, or until it is too
// late to begin another poll.
func (l *lapse) follow(t *testing.T, ctx context.Context, places int, wait time.Duration, told func() bool) bool {
	t.Helper()
	for end := time.Now().Add(wait); !told() && time.Now().Before(end); {
		l.poll(t, ctx, places)
	}
	return told()
}

// poll keeps what one poll tells of the job. The cancellation and the return
// may come in one message, and in any order.
func (l *lapse) poll(t *testing.T, ctx context.Context, places int) {
	t.Helper()
	m := l.hear(t, ctx, places)
	if m == nil {
		return
	}
	for _, j := range m.Jobs {
		switch {
		case j.Kind == kindCompleted && j.JobID == l.given.JobID:
			l.cancelled, l.cancelledAt = &j, m.ObservedAt
		case (j.Kind == kindAssigned || j.Kind == kindAvailable) && j.RunID == l.given.RunID:
			l.returned, l.returnedAt = &j, m.ObservedAt
		}
	}
	l.acknowledge(t, ctx, m.MessageID)
}

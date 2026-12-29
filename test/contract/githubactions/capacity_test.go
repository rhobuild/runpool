// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/actions/scaleset"
)

// TestNothingIsDeliveredAtZeroCapacity holds what lets the controller close
// admission: a session that announces no capacity is given no job.
func TestNothingIsDeliveredAtZeroCapacity(t *testing.T) {
	p := queueAtZeroCapacity(t, "runpool-zero-capacity-contract")

	if runs := p.pollUntilQuiet(t, 0); len(runs) != 0 {
		t.Fatalf("runs %v were delivered while the capacity was 0; the announcement does not close admission", runs)
	}
}

// TestAWaitingJobIsDeliveredAfterARaise holds what makes a close of
// admission harmless: a job that queued meanwhile only waits, and nobody has
// to queue it again while GitHub keeps it queued.
func TestAWaitingJobIsDeliveredAfterARaise(t *testing.T) {
	p := queueAtZeroCapacity(t, "runpool-raised-capacity-contract")
	if runs := p.pollUntilQuiet(t, 0); len(runs) != 0 {
		t.Fatalf("runs %v were delivered while the capacity was 0, so nothing waited for the raise", runs)
	}

	if runs := p.pollUntilQuiet(t, 1); !slices.Contains(runs, p.run) {
		t.Fatalf("after the raise, runs %v were delivered; want run %d, which queued while the capacity was 0", runs, p.run)
	}
}

// TestAPlaceGoesToTheSetWhoseJobWaits holds what lets one place serve many
// scale sets: a set that finds no work gives the place back, and the next one
// that announces it is given the job that waited. Together they never announce
// more than that place.
func TestAPlaceGoesToTheSetWhoseJobWaits(t *testing.T) {
	f := against(t)
	at, repo := f.Repository, f.RepositoryA
	api := at.API()

	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Minute)
	defer cancel()
	verifyOrganizationProbeFixtures(t, ctx, api, repo)

	gh, client := newWrapper(t, at), newClient(t, at)
	quiet, asked := makeSet(t, gh, uniqueName(t)), makeSet(t, gh, uniqueName(t))
	first := &capacityProbe{ctx: ctx, session: openContractSession(t, ctx, client, quiet.ID, "runpool-first-place-contract")}
	next := &capacityProbe{ctx: ctx, session: openContractSession(t, ctx, client, asked.ID, "runpool-next-place-contract")}

	next.run = dispatchOrganizationProbe(t, ctx, api, repo, asked.Name)
	t.Cleanup(func() { cancelProbeRun(t, api, repo, next.run) })

	for _, capacity := range []int{1, 0} {
		if runs := first.pollUntilQuiet(t, capacity); len(runs) != 0 {
			t.Fatalf("at a capacity of %d runs %v were delivered to the set that no job asks for", capacity, runs)
		}
	}
	if runs := next.pollUntilQuiet(t, 1); !slices.Contains(runs, next.run) {
		t.Fatalf("with the place of the other set, runs %v were delivered; want run %d, which waited", runs, next.run)
	}
}

// capacityProbe is one session of a scale set of its own, with the one run
// that asks for it.
type capacityProbe struct {
	ctx     context.Context
	session *scaleset.MessageSessionClient
	last    int
	run     int64
}

// queueAtZeroCapacity dispatches a run once the broker has answered a poll
// that announced no capacity, so that the run queues under that zero and not
// under the state of a new session.
func queueAtZeroCapacity(t *testing.T, owner string) *capacityProbe {
	t.Helper()
	f := against(t)
	at, repo := f.Repository, f.RepositoryA
	api := at.API()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	t.Cleanup(cancel)
	verifyOrganizationProbeFixtures(t, ctx, api, repo)

	set := makeSet(t, newWrapper(t, at), uniqueName(t))
	p := &capacityProbe{
		ctx:     ctx,
		session: openContractSession(t, ctx, newClient(t, at), set.ID, owner),
	}
	if runs := p.pollUntilQuiet(t, 0); len(runs) != 0 {
		t.Fatalf("the new scale set was given runs %v before one was dispatched", runs)
	}

	p.run = dispatchOrganizationProbe(t, ctx, api, repo, set.Name)
	t.Cleanup(func() { cancelProbeRun(t, api, repo, p.run) })
	return p
}

// pollUntilQuiet polls with the capacity until the broker delivers a job or
// completes an empty poll, and returns the runs that it delivered. An offer
// is a delivery too, since the controller takes each one.
func (p *capacityProbe) pollUntilQuiet(t *testing.T, capacity int) []int64 {
	t.Helper()
	const polls = 3
	for range polls {
		msg := p.poll(t, capacity)
		if msg == nil {
			t.Logf("capacity %d: the broker completed an empty poll", capacity)
			return nil
		}
		if s := msg.Statistics; s != nil {
			t.Logf("capacity %d: available=%d assigned=%d acquired=%d", capacity,
				s.TotalAvailableJobs, s.TotalAssignedJobs, s.TotalAcquiredJobs)
		}
		var runs []int64
		for _, job := range msg.JobAssignedMessages {
			t.Logf("capacity %d: assigned %s/%s run %d", capacity, job.OwnerName, job.RepositoryName, job.WorkflowRunID)
			runs = append(runs, job.WorkflowRunID)
		}
		for _, job := range msg.JobAvailableMessages {
			t.Logf("capacity %d: offered %s/%s run %d", capacity, job.OwnerName, job.RepositoryName, job.WorkflowRunID)
			runs = append(runs, job.WorkflowRunID)
		}
		if len(runs) != 0 {
			return runs
		}
	}
	t.Fatalf("capacity %d: %d polls brought neither a job nor an empty answer", capacity, polls)
	return nil
}

// poll waits for the broker's own long-poll answer and acknowledges it. A
// local deadline is a failed measurement, not an empty answer.
func (p *capacityProbe) poll(t *testing.T, capacity int) *scaleset.RunnerScaleSetMessage {
	t.Helper()
	ctx, cancel := context.WithTimeout(p.ctx, 75*time.Second)
	defer cancel()
	msg, err := p.session.GetMessage(ctx, p.last, capacity)
	if err != nil {
		t.Fatalf("capacity %d: the poll did not complete at the broker: %v", capacity, err)
	}
	if msg == nil {
		return nil
	}
	if err := p.session.DeleteMessage(p.ctx, msg.MessageID); err != nil {
		t.Fatalf("capacity %d: acknowledge message %d: %v", capacity, msg.MessageID, err)
	}
	p.last = msg.MessageID
	return msg
}

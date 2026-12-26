// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package app

import (
	"context"
	"errors"
	"net"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/assignment"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/legacy/capsule"
	"github.com/rhobuild/runpool/v2/internal/legacy/lease"
	"github.com/rhobuild/runpool/v2/internal/legacy/store"
)

// silentStore takes the one connection of the store and keeps it to the end of
// the test, so that whatever asks the store for something waits.
func (h *harness) silentStore(t *testing.T) {
	taken, end := make(chan struct{}), make(chan struct{})
	go func() {
		_ = h.store.Tx(context.Background(), func(*store.Tx) error {
			close(taken)
			<-end
			return nil
		})
	}()
	<-taken
	t.Cleanup(func() { close(end) })
}

// leased gives a job of its own a lease in that state.
func (h *harness) leased(t *testing.T, state store.LeaseState) store.Lease {
	t.Helper()
	if err := h.deliver(demand("job", "app", 1)); err != nil {
		t.Fatal(err)
	}
	lease, _ := leaseFor(t, h, "job")
	driveLeaseTo(t, h, lease.ID, state)
	return reloadLease(t, h, lease.ID)
}

// silentSession answers no call before the context of the call ends. What it
// has to do when it is asked to acknowledge, it does first.
type silentSession struct {
	stubSession
	acknowledge func()
}

func (s *silentSession) Acknowledge(context.Context, assignment.SourceDeliveryID) error {
	s.acknowledge()
	return nil
}

func (s *silentSession) Close(ctx context.Context) error {
	<-ctx.Done()
	return ctx.Err()
}

// silentProvider is GitHub when it takes a call and never answers.
type silentProvider struct {
	fakeRegistry
	ensured func()
}

func (p *silentProvider) EnsureScaleSet(context.Context, string, string, int, bool, func() error) (githubactions.ScaleSet, error) {
	p.ensured()
	return githubactions.ScaleSet{ID: 7}, nil
}

func (p *silentProvider) RemoveRunner(ctx context.Context, _ int) error {
	<-ctx.Done()
	return ctx.Err()
}

// silentCapsule is an engine that never brings the capsule to the point of
// running.
type silentCapsule struct{ fakeCapsule }

func (*silentCapsule) Prepare(ctx context.Context, _ capsule.Spec, _ capsule.ResourceRecorder) (capsule.PreparedRuntime, error) {
	<-ctx.Done()
	return capsule.PreparedRuntime{}, ctx.Err()
}

// silentRemover is an engine that never removes the capsule.
type silentRemover struct{ lease.Remover }

func (silentRemover) RemoveOwnedContainer(ctx context.Context, _ string, _ assignment.InstanceID, _ assignment.LeaseID) error {
	<-ctx.Done()
	return ctx.Err()
}

// silentWaiter is a capsule that never says that it ended.
type silentWaiter struct{ fakeWaiter }

func (*silentWaiter) WaitExit(ctx context.Context, _ string) (int64, error) {
	<-ctx.Done()
	return 0, ctx.Err()
}

// TestWhatNeverAnswersIsGivenUp: each step that waits for the store, for GitHub
// or for the engine has a limit of its own, because the goroutine that waits is
// one that a job or the end of the process needs.
func TestWhatNeverAnswersIsGivenUp(t *testing.T) {
	for _, test := range []struct {
		name  string
		limit time.Duration
		step  func(*testing.T, *harness) func()
	}{
		{"the state of an attempt", 15 * time.Second, func(t *testing.T, h *harness) func() {
			h.silentStore(t)
			return func() {
				h.srv.executor.advanceAttempt(t.Context(), "attempt", store.AttemptPreparing, store.AttemptPrepared)
			}
		}},
		{"the place of a job that ended", 15 * time.Second, func(t *testing.T, h *harness) func() {
			h.silentStore(t)
			return func() { h.srv.executor.releaseCreditIfDone(h.bind, "lease") }
		}},
		{"the outcome of a look at the networks", sandboxRecordBudget, func(t *testing.T, h *harness) func() {
			h.silentStore(t)
			return func() { h.srv.recordSandboxPass(t.Context(), nil) }
		}},
		{"what a job is known to have done", 15 * time.Second, func(t *testing.T, h *harness) func() {
			h.silentStore(t)
			return func() {
				_ = h.srv.executor.leases.RecordEvidence(t.Context(), "lease", store.EvidenceStartAuthorized)
			}
		}},
		{"what was seen of the start of a job", 15 * time.Second, func(t *testing.T, h *harness) func() {
			h.silentStore(t)
			return func() {
				_ = h.srv.executor.leases.RecordStartObservation(t.Context(), "lease", assignment.ObservedRunning)
			}
		}},
		{"the end of a lease", 30 * time.Second, func(t *testing.T, h *harness) func() {
			h.silentStore(t)
			return func() { _ = h.srv.executor.leases.Finalize(t.Context(), "lease", assignment.NoObservation) }
		}},
		{"a lease whose cleanup failed", 15 * time.Second, func(t *testing.T, h *harness) func() {
			h.silentStore(t)
			return func() { h.srv.executor.leases.Quarantine("lease") }
		}},
		{"what a person decided of an attempt", 30 * time.Second, func(t *testing.T, h *harness) func() {
			h.silentStore(t)
			return func() {
				_ = h.srv.applyResolution(t.Context(), ResolveRequest{
					Op: opResolve, Attempt: "attempt", Decision: DecisionRetry, Reason: "it did not run", Actor: "a person"})
			}
		}},
		{"a person's command that asks for nothing", 30 * time.Second, func(t *testing.T, h *harness) func() {
			conn, caller := net.Pipe()
			t.Cleanup(func() { caller.Close() })
			return func() { h.srv.answerResolution(t.Context(), conn) }
		}},
		{"what an acknowledgement ended with", 15 * time.Second, func(t *testing.T, h *harness) func() {
			delivery, err := h.srv.supervisor.persistDelivery(t.Context(), h.bind, &githubactions.Message{ID: 1})
			if err != nil {
				t.Fatal(err)
			}
			h.bind.session = &silentSession{acknowledge: func() { h.silentStore(t) }}
			return func() { h.srv.supervisor.acknowledgeDelivery(t.Context(), h.bind, delivery, 1) }
		}},
		{"the number of a scale set", 15 * time.Second, func(t *testing.T, h *harness) func() {
			h.bind.gh = &silentProvider{ensured: func() { h.silentStore(t) }}
			return func() { _ = h.srv.supervisor.ensureScaleSet(t.Context(), h.bind) }
		}},
		{"a job that a crash cut", interruptedLeaseBudget, func(t *testing.T, h *harness) func() {
			lease := h.leased(t, store.LeaseCleaning)
			h.silentStore(t)
			return func() {
				h.srv.reconciler.resolveInterrupted(t.Context(), h.bind, lease, engine.OwnedContainer{}, false)
			}
		}},
		{"the removal of a runner at GitHub", recoveryBudget, func(t *testing.T, h *harness) func() {
			lease := h.leased(t, store.LeaseProvisioning)
			h.inStore(func(tx *store.Tx) error { return tx.RecordGitHubRunnerID(lease.AttemptID, 5) })
			h.bind.gh = &silentProvider{}
			return func() {
				_ = h.srv.executor.recoverCapsuleFailure(t.Context(), h.bind, lease.ID, assignment.NoObservation)
			}
		}},
		{"the capsule of a job that ended after a restart", recoveryBudget, func(t *testing.T, h *harness) func() {
			lease := h.leased(t, store.LeaseWorkloadRunning)
			recorder := h.srv.executor.leases.Recorder(t.Context(), lease.ID)
			intent, err := recorder.Plan("container", "capsule", "capsule")
			if err := errors.Join(err, recorder.Creating(intent), recorder.Confirm(intent, "capsule")); err != nil {
				t.Fatal(err)
			}
			h.useRemover(silentRemover{})
			h.srv.executor.waiter, h.bind.gh = &fakeWaiter{}, &fakeRegistry{}
			return func() {
				h.srv.reconciler.adopt(h.bind, lease, "capsule")
				<-h.srv.ownership.wait()
			}
		}},
		{"the close of a session that failed", 15 * time.Second, func(t *testing.T, h *harness) func() {
			h.bind.session = &silentSession{}
			h.bind.newSession = func(context.Context) (providerSession, error) { return nil, nil }
			return func() { h.srv.supervisor.discardSpentSession(t.Context(), h.bind, receiveFailuresBeforeReopen) }
		}},
		{"the close of the sessions at the end", SessionCloseBudget, func(_ *testing.T, h *harness) func() {
			h.bind.session = &silentSession{}
			return h.srv.supervisor.closeSessions
		}},
		{"a capsule that is not made", capsulePrepTimeout, func(t *testing.T, h *harness) func() {
			lease := h.leased(t, store.LeaseReserved)
			h.srv.executor.capsule, h.bind.gh = &silentCapsule{}, &fakeRegistry{}
			return func() { h.srv.executor.runCapsule(h.bind, lease) }
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t, 1)
				wait := test.step(t, h)
				start := time.Now()
				wait()
				if took := time.Since(start); took != test.limit {
					t.Errorf("it was given up after %s; want %s", took, test.limit)
				}
			})
		})
	}
}

// TestAnAdoptedJobKeepsWhatItsTierGivesIt: a restart neither gives a job more
// time nor takes its place away when it ends.
func TestAnAdoptedJobKeepsWhatItsTierGivesIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, 1)
		began := time.Now()
		if !h.srv.alloc.TryReserve(h.bind.key) {
			t.Fatal("there is no place for the job")
		}
		lease := h.leased(t, store.LeaseWorkloadRunning)
		lease.CreatedAt = began // The database has a clock of its own.
		h.srv.executor.waiter, h.bind.gh = &silentWaiter{}, &fakeRegistry{}

		time.Sleep(time.Hour)
		h.srv.reconciler.adopt(h.bind, lease, "container")
		<-h.srv.ownership.wait()

		if ran, ceiling := time.Since(began), h.bind.tier.Ceiling(); ran != ceiling {
			t.Errorf("the job had %s; its tier gives it %s", ran, ceiling)
		}
		if active := h.srv.alloc.Active(h.bind.key); active != 0 {
			t.Errorf("%d places are still taken", active)
		}
	})
}

package app

import (
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/assignment"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/legacy/store"
)

// Startup recovery tests execute the real reconciler against durable leases
// in SQLite and assert the resulting lease and attempt states.

// reachableEvidence lists, per capsule state, the evidence values a
// crash can actually leave together with it. Preparation and start
// authorization happen while the lease is runtime_registered, and the
// running/exit observations from workload_running onward; failure states
// are reachable from any point, so they combine with everything.
func reachableEvidence(s store.LeaseState) []store.Evidence {
	all := []store.Evidence{
		store.EvidenceNotStarted, store.EvidenceRuntimePrepared,
		store.EvidenceStartAuthorized, store.EvidenceRunningObserved,
		store.EvidenceExitObserved,
	}
	switch s {
	case store.LeaseReserved, store.LeaseProvisioning:
		return all[:1] // nothing is prepared before registration
	case store.LeaseWorkloadRunning:
		// The transition to workload_running happens once a start
		// succeeded; authorized-only is possible when recording the
		// running observation failed and the loop continued.
		return all[2:]
	default:
		return all
	}
}

// TestRecoveryMatrix is the cartesian product of capsule states and the
// evidence reachable with them. Two properties hold across the whole
// matrix, and they are deliberately independent:
//
//   - cleanup: every lease ends released, whatever state the crash left,
//     because a lease that cannot be resolved holds its credit forever;
//   - disposition: what becomes of the attempt follows the evidence
//     alone — requeued when nothing was authorized, settled with the
//     observation as its resolution when execution was seen, held for
//     review when a start was authorized and no runtime remains to
//     prove its outcome.
func TestRecoveryMatrix(t *testing.T) {
	states := []store.LeaseState{
		store.LeaseReserved, store.LeaseProvisioning, store.LeaseRuntimeRegistered,
		store.LeaseWorkloadRunning, store.LeaseDraining, store.LeaseCleaning,
		store.LeaseFailed, store.LeaseQuarantined, store.LeaseReleased,
	}
	for _, from := range states {
		for _, evidence := range reachableEvidence(from) {
			t.Run(string(from)+"/"+string(evidence), func(t *testing.T) {
				h := newHarness(t, 1)
				workload := "job-" + string(from) + "-" + string(evidence)
				if err := h.deliver(demand(workload, "app", 2)); err != nil {
					t.Fatal(err)
				}
				lease, attemptID := leaseFor(t, h, assignment.SourceWorkloadKey(workload))
				driveLeaseTo(t, h, lease.ID, from)
				h.recordEvidence(lease.ID, evidence)

				h.resolveWithoutRuntime(t.Context(), reloadLease(t, h, lease.ID))

				if got := reloadLease(t, h, lease.ID); got.State != store.LeaseReleased {
					t.Errorf("a %s lease ended %s; it still holds its credit", from, got.State)
				}

				var (
					wantState      store.AttemptState
					wantResolution assignment.Resolution
				)
				switch evidence {
				case store.EvidenceNotStarted, store.EvidenceRuntimePrepared:
					wantState = store.AttemptReady
				case store.EvidenceStartAuthorized:
					// No runtime remains; nothing can be proven.
					wantState = store.AttemptManualReview
				case store.EvidenceRunningObserved:
					wantState, wantResolution = store.AttemptSettled, assignment.ResolutionStartedObserved
				default:
					wantState, wantResolution = store.AttemptSettled, assignment.ResolutionCompletedObserved
				}
				got := attemptState(t, h, attemptID)
				if got.State != wantState {
					t.Errorf("attempt = %s from %s with %s; want %s", got.State, from, evidence, wantState)
				}
				if wantResolution != "" && got.Resolution != wantResolution {
					t.Errorf("resolution = %s from %s with %s; want %s", got.Resolution, from, evidence, wantResolution)
				}
			})
		}
	}
}

// TestCapsuleFailureRecoverySurvivesAMissingBinding: a lease whose
// target is no longer configured reaches recoverCapsuleFailure with a
// nil binding, which must not panic — it happens during startup, where
// a panic takes down recovery for every other lease with it.
func TestCapsuleFailureRecoverySurvivesAMissingBinding(t *testing.T) {
	h := newHarness(t, 1)
	if err := h.deliver(demand("job-orphan", "app", 3)); err != nil {
		t.Fatal(err)
	}
	lease, _ := leaseFor(t, h, "job-orphan")

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("recoverCapsuleFailure panicked with a missing binding: %v", r)
		}
	}()
	if err := h.srv.executor.recoverCapsuleFailure(t.Context(), nil, lease.ID, assignment.NoObservation); err != nil {
		t.Fatalf("recoverCapsuleFailure with a missing binding: %v", err)
	}
}

// TestAdoptableStopsAtDraining: adoption means "still executing, wait it
// out". Past draining the lease is being unwound, and adopting one would
// walk it to running and then attempt a release guarded on
// workload_running — a state conflict that returns before any cleanup,
// leaving the credit held and the privileged container exempt from the
// orphan sweep for the life of the process.
func TestAdoptableStopsAtDraining(t *testing.T) {
	for state, want := range map[store.LeaseState]bool{
		store.LeaseReserved:          true,
		store.LeaseProvisioning:      true,
		store.LeaseRuntimeRegistered: true,
		store.LeaseWorkloadRunning:   true,
		store.LeaseDraining:          false,
		store.LeaseCleaning:          false,
		store.LeaseFailed:            false,
		store.LeaseQuarantined:       false,
		store.LeaseReleased:          false,
	} {
		if got := adoptable(state); got != want {
			t.Errorf("adoptable(%s) = %v; want %v", state, got, want)
		}
	}
}

// TestPrunePeriodicallyHonoursTheWindow covers the wiring, not the
// predicate: the SQL is proved in internal/legacy/store, where a lease can be
// aged. What only this layer can show is that the window reaches the
// pass at all — zero means the operator asked for every record to be
// kept and nothing runs, and a live window does not touch work that just
// finished.
func TestPrunePeriodicallyHonoursTheWindow(t *testing.T) {
	h := newHarness(t, 1)
	if err := h.deliver(demand("job-1", "p1", 1)); err != nil {
		t.Fatal(err)
	}
	h.serve()
	launched := h.launchedAttempts()
	if len(launched) != 1 {
		t.Fatalf("launched %v; want one", launched)
	}
	lease := h.leases[launched[0]]
	h.inStore(func(tx *store.Tx) error {
		for _, step := range [][2]store.LeaseState{
			{store.LeaseReserved, store.LeaseProvisioning},
			{store.LeaseProvisioning, store.LeaseRuntimeRegistered},
			{store.LeaseRuntimeRegistered, store.LeaseDraining},
			{store.LeaseDraining, store.LeaseCleaning},
			{store.LeaseCleaning, store.LeaseReleased},
		} {
			if err := tx.TransitionLease(lease.ID, step[0], step[1]); err != nil {
				return err
			}
		}
		return tx.Settle(lease.AttemptID, store.AttemptLeased, assignment.ResolutionCompletedObserved)
	})

	for _, window := range []time.Duration{0, 24 * time.Hour} {
		h.srv.reconciler.leaseHistory = window
		h.srv.reconciler.prunePeriodically(h.t.Context())
		h.inStore(func(tx *store.Tx) error {
			if _, err := tx.LeaseByID(lease.ID); err != nil {
				t.Errorf("a %s window forgot a lease that finished a moment ago: %v", window, err)
			}
			return nil
		})
	}
}

// TestRecoveryRefinesFromTheRuntimeItStillHolds is the half of the
// matrix above that a crash with a surviving container reaches: the
// authorized start whose outcome the container itself can answer. The
// matrix hands recovery no runtime, so its start_authorized row is held
// for a person — right when nothing remains to ask, and the only
// answer when something does. An exited runtime settles the attempt as
// completed; one the daemon proves never started returns it to the
// queue. Both otherwise land in manual review, which is a person paged
// for a question the pass could have answered itself.
func TestRecoveryRefinesFromTheRuntimeItStillHolds(t *testing.T) {
	for name, tc := range map[string]struct {
		obs            assignment.ExecutionObservation
		wantState      store.AttemptState
		wantResolution assignment.Resolution
	}{
		"an exited runtime settles as completed": {
			obs: assignment.ObservedExited, wantState: store.AttemptSettled,
			wantResolution: assignment.ResolutionCompletedObserved,
		},
		"a runtime that never started returns the attempt to the queue": {
			obs: assignment.ObservedCreated, wantState: store.AttemptReady,
		},
		"a runtime that cannot answer holds the attempt for a person": {
			obs: assignment.ObservedUnavailable, wantState: store.AttemptManualReview,
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, 1)
			workload := "job-refine-" + string(tc.obs)
			if err := h.deliver(demand(workload, "app", 4)); err != nil {
				t.Fatal(err)
			}
			lease, attemptID := leaseFor(t, h, assignment.SourceWorkloadKey(workload))
			driveLeaseTo(t, h, lease.ID, store.LeaseWorkloadRunning)
			h.recordEvidence(lease.ID, store.EvidenceStartAuthorized)

			h.resolveWithRuntime(t.Context(), reloadLease(t, h, lease.ID), tc.obs)

			if got := reloadLease(t, h, lease.ID); got.State != store.LeaseReleased {
				t.Errorf("lease = %s; want released", got.State)
			}
			got := attemptState(t, h, attemptID)
			if got.State != tc.wantState {
				t.Errorf("attempt = %s with observation %s; want %s", got.State, tc.obs, tc.wantState)
			}
			if got.Resolution != tc.wantResolution {
				t.Errorf("resolution = %q; want %q", got.Resolution, tc.wantResolution)
			}
		})
	}
}

// TestAnAbortAfterRunningObservedIsRequeuedOnRestart: the supervisor
// writes `running` once the start exec returns — before the runner is
// forked. A capsule that aborts in that stretch (no credential, a
// prepare failure, a fork that fails) exits carrying the one code
// reserved for "the runner never owned the job", and that code exists
// for exactly this: by the time a controller inspects it, the daemon
// says `exited` and nothing inside can be read.
//
// The live wait requeues it. Adoption requeues it. Restart destroyed the
// container unread and settled the attempt as started — the same facts
// answered differently by whether the controller happened to be alive,
// with a job that provably never ran never served again locally.
func TestAnAbortAfterRunningObservedIsRequeuedOnRestart(t *testing.T) {
	for name, tc := range map[string]struct {
		obs            assignment.ExecutionObservation
		wantState      store.AttemptState
		wantResolution assignment.Resolution
	}{
		"an abort returns the attempt to the queue": {
			obs: assignment.ObservedCreated, wantState: store.AttemptReady,
		},
		"a real exit settles as completed": {
			obs: assignment.ObservedExited, wantState: store.AttemptSettled,
			wantResolution: assignment.ResolutionCompletedObserved,
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, 1)
			workload := "job-restart-" + string(tc.obs)
			if err := h.deliver(demand(workload, "app", 6)); err != nil {
				t.Fatal(err)
			}
			lease, attemptID := leaseFor(t, h, assignment.SourceWorkloadKey(workload))
			driveLeaseTo(t, h, lease.ID, store.LeaseWorkloadRunning)
			// The evidence a serving reaches once its start exec returns.
			h.recordEvidence(lease.ID, store.EvidenceRunningObserved)

			h.resolveWithRuntime(t.Context(), reloadLease(t, h, lease.ID), tc.obs)

			got := attemptState(t, h, attemptID)
			if got.State != tc.wantState {
				t.Errorf("attempt = %s after a capsule reporting %s; want %s",
					got.State, tc.obs, tc.wantState)
			}
			if got.Resolution != tc.wantResolution {
				t.Errorf("resolution = %q; want %q", got.Resolution, tc.wantResolution)
			}
		})
	}
}

// TestAForgedAccountLosesToTheProviderOnEveryPath is the security
// review's RP-SEC-001.
//
// The supervisor's state file lives on a tmpfs inside the capsule, and
// the job's own daemon can reach it — the threat model says so, and says
// the protection is that a provider still holding the runner busy
// outranks the capsule's word that it never started. That promise names
// no path, and only one path kept it: the serving loop's failure
// handler. The recovery that resumes an interrupted release believed the
// capsule, so a job that forged "never started" and waited for the
// controller to die mid-cleanup had its own attempt returned to the
// queue on the strength of a file it wrote.
//
// Contained — GitHub arbitrates one runner per job, so nothing reruns —
// and the promise is the one protection stated against the one surface
// the design admits is forgeable, which is why it holds everywhere now.
func TestAForgedAccountLosesToTheProviderOnEveryPath(t *testing.T) {
	h := newHarness(t, 1)
	if err := h.deliver(demand("job-forged", "app", 7)); err != nil {
		t.Fatal(err)
	}
	lease, attemptID := leaseFor(t, h, "job-forged")
	driveLeaseTo(t, h, lease.ID, store.LeaseCleaning)
	h.recordEvidence(lease.ID, store.EvidenceRunningObserved)

	// The registration the provider still holds, and its refusal.
	if err := h.store.Tx(t.Context(), func(tx *store.Tx) error {
		return tx.RecordGitHubRunnerID(attemptID, 4242)
	}); err != nil {
		t.Fatal(err)
	}
	h.bind.gh = &fakeRegistry{removeErr: githubactions.ErrJobStillRunning}

	// The forgery: the capsule says it never handed the job over.
	h.resolveWithRuntime(t.Context(), reloadLease(t, h, lease.ID), assignment.ObservedCreated)

	got := attemptState(t, h, attemptID)
	if got.State == store.AttemptReady {
		t.Fatalf("the attempt was returned to the queue on the capsule's own word while the "+
			"provider still held its runner busy; state=%s", got.State)
	}
	if got.State != store.AttemptSettled || got.Resolution != assignment.ResolutionStartedObserved {
		t.Errorf("attempt = %s/%q; the provider's account is what settles this",
			got.State, got.Resolution)
	}
}

// TestARecordedForgeryLosesToTheProviderToo is the narrower interleaving
// of the same attack, and the one a first fix would have left open.
//
// A recovery that fails records what it measured before destroying the
// container that proves it, so its retry arrives with nothing to measure
// and reads that record back. Ask the provider before the read-back and
// the question is about an absence: the refusal comes in, does not match
// the observation it was asked about, is discarded — and the recorded
// forgery then decides the disposition. The refusal was heard and
// thrown away.
func TestARecordedForgeryLosesToTheProviderToo(t *testing.T) {
	h := newHarness(t, 1)
	if err := h.deliver(demand("job-recorded", "app", 8)); err != nil {
		t.Fatal(err)
	}
	lease, attemptID := leaseFor(t, h, "job-recorded")
	driveLeaseTo(t, h, lease.ID, store.LeaseCleaning)
	h.recordEvidence(lease.ID, store.EvidenceRunningObserved)

	// What the failed pass wrote down: the capsule's own account.
	if err := h.store.Tx(t.Context(), func(tx *store.Tx) error {
		if err := tx.RecordGitHubRunnerID(attemptID, 4242); err != nil {
			return err
		}
		return tx.RecordLeaseStartObservation(lease.ID, assignment.ObservedCreated)
	}); err != nil {
		t.Fatal(err)
	}
	h.bind.gh = &fakeRegistry{removeErr: githubactions.ErrJobStillRunning}

	// This pass measures nothing: the container is gone.
	h.srv.executor.capsule = &fakeCapsule{obs: assignment.ObservedAbsent}
	h.srv.reconciler.resolveInterrupted(t.Context(), h.bind, reloadLease(t, h, lease.ID),
		engine.OwnedContainer{}, false)

	if got := attemptState(t, h, attemptID); got.State == store.AttemptReady {
		t.Errorf("the recorded forgery returned the attempt to the queue while the provider, "+
			"asked in this very pass, said the runner was busy; state=%s", got.State)
	}
}

// TestAStrandedAttemptAsksTheProviderToo: the third path that ends a
// serving. The invariant sweep disposes of an attempt whose lease is
// already released — a state release-and-disposition committing together
// makes unreachable, which is exactly why the sweep exists — and it
// rules on the same forgeable observation the other two do.
//
// Left out, the one place reached only by an invariant already broken
// would be the one place a forged account is still believed. Its two
// siblings had tests and this did not: reverting only this call left the
// whole suite green.
func TestAStrandedAttemptAsksTheProviderToo(t *testing.T) {
	h := newHarness(t, 1)
	if err := h.deliver(demand("job-stranded-forged", "app", 9)); err != nil {
		t.Fatal(err)
	}
	lease, attemptID := leaseFor(t, h, "job-stranded-forged")
	driveLeaseTo(t, h, lease.ID, store.LeaseReleased)
	h.recordEvidence(lease.ID, store.EvidenceRunningObserved)

	if err := h.store.Tx(t.Context(), func(tx *store.Tx) error {
		return tx.RecordGitHubRunnerID(attemptID, 4242)
	}); err != nil {
		t.Fatal(err)
	}
	h.bind.gh = &fakeRegistry{removeErr: githubactions.ErrJobStillRunning}

	// The released lease with an open attempt is what the sweep finds.
	var stranded int
	h.inStore(func(tx *store.Tx) error {
		found, err := tx.StrandedAttempts()
		stranded = len(found)
		return err
	})
	if stranded != 1 {
		t.Fatalf("the sweep found %d stranded attempts; this test is about the path that "+
			"handles one", stranded)
	}

	h.resolveWithRuntime(t.Context(), reloadLease(t, h, lease.ID), assignment.ObservedCreated)

	if got := attemptState(t, h, attemptID); got.State == store.AttemptReady {
		t.Errorf("the sweep returned the attempt to the queue on the capsule's own word "+
			"while the provider held its runner busy; state=%s", got.State)
	}
}

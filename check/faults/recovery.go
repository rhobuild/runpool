// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

func init() { List = append(List, recovery...) }

// recovery is what would lose a job, or run it twice, when the program or
// GitHub stops in the middle.
var recovery = []Fault{
	{
		Name: "the program serves though it does not know what runs on its host",
		File: controller,
		Old:  "	if err := s.reconciler.reconcile(ctx); err != nil {",
		New:  "	if err := error(nil); err != nil {",
		Test: "TestServeEndsWhatItStarts/a_start_that_fails,_a_job_adopted",
	},
	{
		Name: "a message is acknowledged before its jobs are kept",
		File: delivery,
		Old:  "		delivery, err := s.persistDelivery(ctx, b, msg)",
		New: `		_ = b.session.Acknowledge(ctx, msg.ID)
		delivery, err := s.persistDelivery(ctx, b, msg)`,
		Test: "TestACancellationIsDurableBeforeTheMessageIsAcknowledged",
	},
	{
		Name: "a job starts, and nothing says that it may have",
		File: runtime,
		Old: `	if err := e.leases.RecordEvidence(ctx, lease.ID, store.EvidenceStartAuthorized); err != nil {
		log.Error("cannot record the start authorization", "error", err)
		e.recoverCapsuleFailure(ctx, b, lease.ID, startObs)
		return
	}
`,
		Test: "TestStartFaultMatrix",
	},
	{
		Name: "a job starts though the store did not keep that it may",
		File: runtime,
		Old: `		log.Error("cannot record the start authorization", "error", err)
		e.recoverCapsuleFailure(ctx, b, lease.ID, startObs)
		return
`,
		Test: "TestNothingStartsThatTheStoreDoesNotKnow",
	},
	{
		Name: "a job that another attempt took is started again",
		File: runtime,
		Old:  "		return tx.AuthorizeStart(lease.ID, attemptID)",
		New: `		_ = tx.AuthorizeStart(lease.ID, attemptID)
		return nil`,
		Test: "TestASupersededAttemptIsNeverStarted",
	},
	{
		Name: "the place of a job comes back while its capsule is still there",
		File: runtime,
		Old:  "	if !lease.State.Terminal() {",
		New:  "	if false {",
		Test: "TestAPlaceComesBackWithTheLastOfWhatTheJobHad",
	},
	{
		Name: "a job that GitHub says is running goes back to the queue",
		File: runtime,
		Old:  "	if runnerGitHubID != 0 && b != nil {",
		New:  "	if false {",
		Test: "TestAForgedAccountLosesToTheProviderOnEveryPath",
	},
	{
		Name: "a restart gives a job its whole time again",
		File: reconcile,
		Old:  "remainingCeiling(b.tier, lease.CreatedAt))",
		New:  "remainingCeiling(b.tier, time.Now()))",
		Test: "TestAnAdoptedJobKeepsWhatItsTierGivesIt",
	},
	{
		Name: "a job that outlived a restart keeps its place when it ends",
		File: reconcile,
		Old: `		defer r.ownership.release(lease.ID)
		defer r.executor.releaseCreditIfDone(b, lease.ID)
`,
		New: `		defer r.ownership.release(lease.ID)
`,
		Test: "TestAnAdoptedJobKeepsWhatItsTierGivesIt",
	},
	{
		Name: "the sweep takes the capsule of a job that began while it looked",
		File: reconcile,
		Old: `	containers, err := r.objects.ListOwnedContainers(ctx, r.store.InstanceID())
	if err != nil {
		return err
	}
	networks, err := r.objects.ListOwnedNetworks(ctx, r.store.InstanceID())
	if err != nil {
		return err
	}
	volumes, err := r.objects.ListOwnedVolumes(ctx, r.store.InstanceID())
	if err != nil {
		return err
	}
	keep, err := liveLeases()
	if err != nil {
		return err
	}
`,
		New: `	keep, err := liveLeases()
	if err != nil {
		return err
	}
	containers, err := r.objects.ListOwnedContainers(ctx, r.store.InstanceID())
	if err != nil {
		return err
	}
	networks, err := r.objects.ListOwnedNetworks(ctx, r.store.InstanceID())
	if err != nil {
		return err
	}
	volumes, err := r.objects.ListOwnedVolumes(ctx, r.store.InstanceID())
	if err != nil {
		return err
	}
`,
		Test: "TestALeaseCommittedDuringTheSweepKeepsItsObjects",
	},
	{
		Name: "a delivery of an older version that comes again is taken for another one",
		File: "internal/store/assignment_repository.go",
		Old:  "assignment.DeliveryFingerprintForFormat(assigned, format)",
		New:  "assignment.DeliveryFingerprintForFormat(assigned, assignment.FingerprintFormatLengthPrefixedSHA256)",
		Test: "TestARedeliveryWrittenByThePublishedSchemaUsesItsOriginalFingerprint",
	},
}

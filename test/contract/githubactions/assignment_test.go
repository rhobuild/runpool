// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

const (
	organizationProbeWorkflow    = "organization-cache.yml"
	organizationProbeFixturePath = ".github/workflows/organization-cache.yml"
)

// TestOrganizationJitAssignmentNotBound is the live proof that an
// organization-scoped JIT runner is not bound to a repository when it is
// provisioned.
//
// Broker contract observed live (v0.4.0, GitHub.com): while the session
// announces free capacity, a queued job arrives directly as JobAssigned
// with runnerRequestId=0 — no JobAvailable, no AcquireJobs, no local
// per-job acceptance step. Announcing capacity IS accepting work, which
// is why no poll may announce more than the machine has room for.
//
// The not-bound proof is a symmetric crossover. Repository B's job is
// assigned first, then A's. Two JIT runners start in the opposite
// nominal order — "nominal-a" first, then "nominal-b", each the runner a
// naive autoscaler would have provisioned (with that repository's cache)
// for the demand message it reacted to. JIT generation takes only a name
// and work folder, so if runner nominal-a executes B's job and nominal-b
// executes A's, repository metadata demonstrably does not bind a runner,
// in either direction. This is why organization-scoped scale sets must
// not mount repository caches.
//
// Requirements beyond the organization credential: both repositories carry
// the byte-identical versioned probe workflow, and the machine has a Docker,
// where the two runners start.
func TestOrganizationJitAssignmentNotBound(t *testing.T) {
	// This contract is the whole basis of the organization-scope
	// cache rule: a JIT runner is not bound to the job that caused
	// it, so a repository cache cannot be chosen before the runner
	// knows which repository it got.
	f := against(t)
	at, repoA, repoB := f.Organization, f.RepositoryA, f.RepositoryB

	// Before any job waits, since the image may have to be downloaded.
	runners := openRunners(t)

	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	c := newClient(t, at)
	api := at.API()
	verifyOrganizationProbeFixtures(t, ctx, api, repoA, repoB)

	label := "runpool-org-" + randomHex(t, 5)
	gh := newWrapper(t, at)
	set := makeSet(t, gh, label)

	// Open the listener before dispatch so no assignment can precede the
	// observed cursor.
	session := openContractSession(t, ctx, c, set.ID, "runpool-organization-contract")

	poller := &messagePoller{session: session}
	suffix := uniqueName(t)[len("runpool-ct-"):]

	runB := dispatchOrganizationProbe(t, ctx, api, repoB, label)
	t.Cleanup(func() { cancelProbeRun(t, api, repoB, runB) })
	assignedB := poller.waitAssigned(t, ctx, repoB)
	t.Logf("repository identity %s/%s known before provisioning (assigned from announced capacity)",
		assignedB.OwnerName, assignedB.RepositoryName)

	runA := dispatchOrganizationProbe(t, ctx, api, repoA, label)
	t.Cleanup(func() { cancelProbeRun(t, api, repoA, runA) })
	assignedA := poller.waitAssigned(t, ctx, repoA)
	t.Logf("both jobs now assigned to the scale set: %s then %s, no AcquireJobs involved",
		assignedB.RepositoryName, assignedA.RepositoryName)

	// The naive reaction to A's message: provision a runner "for A".
	nominalA := "cache-probe-a-" + suffix
	runners.start(t, ctx, cancel, gh, set.ID, nominalA)

	started1 := poller.waitStarted(t, ctx)
	t.Logf("JobStarted: runner %q executes %s/%s", started1.RunnerName, started1.OwnerName, started1.RepositoryName)
	if started1.RunnerName != nominalA {
		t.Fatalf("first job started on %q; want %q", started1.RunnerName, nominalA)
	}
	if got := repositoryOf(started1.JobMessageBase); got != repoB {
		t.Fatalf("runner nominally for A executed %s; the crossover proof expects %s", got, repoB)
	}

	nominalB := "cache-probe-b-" + suffix
	runners.start(t, ctx, cancel, gh, set.ID, nominalB)

	started2 := poller.waitStarted(t, ctx)
	t.Logf("JobStarted: runner %q executes %s/%s", started2.RunnerName, started2.OwnerName, started2.RepositoryName)
	if started2.RunnerName != nominalB {
		t.Fatalf("second job started on %q; want %q", started2.RunnerName, nominalB)
	}
	if got := repositoryOf(started2.JobMessageBase); got != repoA {
		t.Fatalf("runner nominally for B executed %s; the crossover proof expects %s", got, repoA)
	}

	// Completion truth comes from the runner exiting and the REST run
	// state. Live finding: JobCompleted messages may arrive very late or
	// not at all while the session idles (observed: successful jobs, six
	// silent minutes) — hard evidence for the design rule that cleanup
	// is triggered by runner exit, hints, timeout and reconciliation,
	// never one signal alone.
	awaitRunConclusion(t, ctx, api, repoB, assignedB.WorkflowRunID)
	awaitRunConclusion(t, ctx, api, repoA, assignedA.WorkflowRunID)
	poller.drainCompletions(t, 20*time.Second)
	t.Log("crossover complete in both directions: repository metadata does not bind a JIT runner")
}

// awaitRunConclusion polls the REST state until the run concludes.
func awaitRunConclusion(t *testing.T, ctx context.Context, api *rest.Client, repo rest.Repository, runID int64) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for {
		run, err := api.Run(ctx, repo, runID)
		if err == nil && run.Status == "completed" && run.Conclusion == "success" {
			t.Logf("run %d on %s: completed/success", runID, repo)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %d on %s did not conclude successfully: %s/%s, %v",
				runID, repo, run.Status, run.Conclusion, err)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("run %d on %s did not conclude: %v", runID, repo, ctx.Err())
		case <-time.After(5 * time.Second):
		}
	}
}

func repositoryOf(j scaleset.JobMessageBase) rest.Repository {
	return rest.Repository(j.OwnerName + "/" + j.RepositoryName)
}

// messagePoller drains the session stream, acknowledging every message
// and remembering the last id, so each wait sees fresh messages only.
type messagePoller struct {
	session *scaleset.MessageSessionClient
	lastID  int
}

func (p *messagePoller) poll(t *testing.T, ctx context.Context, handle func(*scaleset.RunnerScaleSetMessage) bool) {
	t.Helper()
	for {
		if ctx.Err() != nil {
			t.Fatalf("no more messages are waited for: %v", ctx.Err())
		}
		msg, err := p.session.GetMessage(ctx, p.lastID, 2)
		if err != nil {
			t.Fatalf("get message: %v", err)
		}
		if msg == nil {
			continue // empty long poll
		}
		p.lastID = msg.MessageID
		done := handle(msg)
		if err := p.session.DeleteMessage(ctx, msg.MessageID); err != nil {
			t.Fatalf("delete message %d: %v", msg.MessageID, err)
		}
		if done {
			return
		}
	}
}

func (p *messagePoller) waitAssigned(t *testing.T, ctx context.Context, repo rest.Repository) *scaleset.JobAssigned {
	t.Helper()
	var found *scaleset.JobAssigned
	p.poll(t, ctx, func(msg *scaleset.RunnerScaleSetMessage) bool {
		for _, j := range msg.JobAvailableMessages {
			t.Logf("JobAvailable (unexpected in this flow): %s/%s request=%d", j.OwnerName, j.RepositoryName, j.RunnerRequestID)
		}
		for _, j := range msg.JobAssignedMessages {
			t.Logf("JobAssigned: %s/%s run=%d", j.OwnerName, j.RepositoryName, j.WorkflowRunID)
			if repositoryOf(j.JobMessageBase) == repo {
				found = j
			}
		}
		return found != nil
	})
	return found
}

func (p *messagePoller) waitStarted(t *testing.T, ctx context.Context) *scaleset.JobStarted {
	t.Helper()
	var found *scaleset.JobStarted
	p.poll(t, ctx, func(msg *scaleset.RunnerScaleSetMessage) bool {
		if len(msg.JobStartedMessages) > 0 {
			found = msg.JobStartedMessages[0]
		}
		return found != nil
	})
	return found
}

// drainCompletions observes late lifecycle messages briefly and without
// failing: they are hints, not the completion authority.
func (p *messagePoller) drainCompletions(t *testing.T, window time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), window)
	defer cancel()
	for {
		msg, err := p.session.GetMessage(ctx, p.lastID, 2)
		if err != nil {
			if ctx.Err() == nil {
				t.Errorf("observe late completion messages: %v", err)
			}
			return
		}
		if msg == nil {
			return
		}
		for _, j := range msg.JobCompletedMessages {
			t.Logf("late JobCompleted: %s/%s on %q result=%q", j.OwnerName, j.RepositoryName, j.RunnerName, j.Result)
		}
		if err := p.session.DeleteMessage(ctx, msg.MessageID); err != nil {
			if ctx.Err() == nil {
				t.Errorf("acknowledge late completion message %d: %v", msg.MessageID, err)
			}
			return
		}
		p.lastID = msg.MessageID
	}
}

func verifyOrganizationProbeFixtures(t *testing.T, ctx context.Context, api *rest.Client, repos ...rest.Repository) {
	t.Helper()
	fixture, err := os.ReadFile(filepath.Join("testdata", organizationProbeWorkflow))
	if err != nil {
		t.Fatalf("read the organization probe fixture: %v", err)
	}
	want := sha256.Sum256(fixture)
	for _, repo := range repos {
		got, err := api.Digest(ctx, repo, organizationProbeFixturePath)
		if err != nil {
			t.Fatalf("read the organization probe installed on %s: %v", repo, err)
		}
		if got != hex.EncodeToString(want[:]) {
			t.Fatalf("the installed %s on %s differs from testdata/%s; install the versioned fixture",
				organizationProbeFixturePath, repo, organizationProbeWorkflow)
		}
	}
}

// dispatchOrganizationProbe gives the number of the run that it starts. The
// installed workflow writes the correlation id in the title of the run, where a
// person tells one run from another.
func dispatchOrganizationProbe(t *testing.T, ctx context.Context, api *rest.Client, repo rest.Repository, runnerLabel string) int64 {
	t.Helper()
	run, err := api.Dispatch(ctx, repo, organizationProbeWorkflow,
		map[string]string{"correlation_id": randomHex(t, 6), "runner_label": runnerLabel})
	if err != nil {
		t.Fatalf("dispatch %s on %s: %v", organizationProbeWorkflow, repo, err)
	}
	t.Logf("dispatched %s on %s: run %d", organizationProbeWorkflow, repo, run)
	return run
}

// cancelProbeRun cancels only the run created by this contract.
func cancelProbeRun(t *testing.T, api *rest.Client, repo rest.Repository, runID int64) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := api.Cancel(ctx, repo, runID); err != nil {
		t.Errorf("cleanup: cancel run %d on %s: %v", runID, repo, err)
	}
}

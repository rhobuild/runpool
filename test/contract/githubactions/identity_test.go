// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/actions/scaleset"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/evidence"
	"github.com/rhobuild/runpool/v2/test/contract/githubactions/rest"
)

// The identity contract behind the delivery/attempt schema.
//
// The delivery is identified by (binding, message id), the attempt by
// (delivery, job id), and runner_request_id is recorded as a diagnostic
// that may legitimately be zero. This suite establishes what that
// composition rests on:
//
//   - a message id is positive and stable across redelivery;
//   - an unacknowledged message is redelivered with identical content,
//     compared by every field the product processes;
//   - an assignment no runner acquires is cancelled, and its job is not
//     lost: what brings it back, and with which identity, is recorded.
//
// Every message is written down, not only the ones a test is waiting
// for. A harness that records assignments and discards the rest cannot
// say afterwards what accompanied them, and the cancellation of an
// assignment is one of the kinds it would discard.
//
// Discipline the harness holds itself to: one explicit token, never the
// ambient authentication of some CLI; scale sets created under random
// names, adopted never, deleted by the id this run created; the fixture
// workflow verified byte-identical to the versioned copy before any
// dispatch; the runs this suite started are the only ones it cancels;
// and everything observed lands in a redacted evidence artifact whether
// the run passes or fails.
const (
	identityWorkflow    = "identity.yml"
	identityFixturePath = ".github/workflows/identity.yml"
)

type identityFixture struct {
	client  *scaleset.Client
	sets    *githubactions.Client
	api     *rest.Client
	session *scaleset.MessageSessionClient
	label   string
	repo    rest.Repository
	cursor  int

	evidence identityEvidence
}

// identityEvidence is the artifact: everything the run observed, tied to
// the inputs that produced it, written on success and on failure alike.
// It carries ids, digests and timestamps — never tokens, and of the
// repository which one it is, and not its name.
type identityEvidence struct {
	StartedAt     time.Time         `json:"started_at"`
	Repo          string            `json:"repo"`
	ScaleSetLabel string            `json:"scale_set_label"`
	ScaleSetID    int               `json:"scale_set_id"`
	CorrelationID string            `json:"correlation_id"`
	FixtureSHA256 string            `json:"fixture_sha256"`
	WorkflowRunID int64             `json:"workflow_run_id"`
	Messages      []observedMessage `json:"messages"`
	EmptyPolls    int               `json:"empty_polls"`
	Lapse         *lapseEvidence    `json:"lapse,omitempty"`
	Cleanup       map[string]string `json:"cleanup"`
	Outcome       string            `json:"outcome"`
}

func newIdentityFixture(t *testing.T, ctx context.Context) *identityFixture {
	t.Helper()
	with := against(t)
	at := with.Repository
	c := newClient(t, at)
	api := at.API()

	f := &identityFixture{client: c, api: api, repo: with.RepositoryA}
	f.evidence = identityEvidence{
		StartedAt: time.Now().UTC(),
		Repo:      string(with.RepositoryA),
		Cleanup:   map[string]string{},
		Outcome:   "incomplete",
	}
	t.Cleanup(func() { f.writeEvidence(t, with.Evidence) })

	// The installed fixture must be the reviewed fixture. Dispatching an
	// edited workflow measures whatever that edit does, under this
	// suite's name.
	versioned, err := os.ReadFile(filepath.Join("testdata", identityWorkflow))
	if err != nil {
		t.Fatalf("read the versioned fixture: %v", err)
	}
	wantSum := sha256.Sum256(versioned)
	got, err := api.Digest(ctx, f.repo, identityFixturePath)
	if err != nil {
		t.Fatalf("read the installed fixture: %v", err)
	}
	if got != hex.EncodeToString(wantSum[:]) {
		t.Fatalf("the installed %s (sha256 %s) differs from testdata/%s (%s); "+
			"install the versioned fixture before measuring the contract",
			identityFixturePath, got, identityWorkflow, hex.EncodeToString(wantSum[:]))
	}
	f.evidence.FixtureSHA256 = got

	// A random name per run, created not adopted. If the name is somehow
	// taken, that is a foreign resource, and the adapter refuses a set that
	// nobody recorded an intention to create.
	f.label = "runpool-identity-" + randomHex(t, 5)
	f.evidence.ScaleSetLabel = f.label
	gh := newWrapper(t, at)
	f.sets = gh
	set, err := gh.EnsureScaleSet(ctx, "", f.label, 0, false, (&intentRecorder{}).record)
	if err != nil {
		t.Fatalf("create scale set: %v", err)
	}
	f.evidence.ScaleSetID = set.ID
	createdID := set.ID
	t.Cleanup(func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer ccancel()
		// By id, never by name: the id is the only thing this run knows
		// it created.
		if err := gh.DeleteScaleSet(cctx, createdID); err != nil {
			f.evidence.Cleanup["scale_set"] = err.Error()
			t.Errorf("cleanup: scale set %d was not deleted: %v", createdID, err)
		} else {
			f.evidence.Cleanup["scale_set"] = "deleted"
		}
	})

	session, err := c.MessageSessionClient(ctx, set.ID, "runpool-identity")
	if err != nil {
		t.Fatalf("open message session: %v", err)
	}
	f.session = session
	t.Cleanup(func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer ccancel()
		if err := session.Close(cctx); err != nil {
			f.evidence.Cleanup["session"] = err.Error()
			t.Errorf("cleanup: message session was not closed: %v", err)
		} else {
			f.evidence.Cleanup["session"] = "closed"
		}
	})
	return f
}

func randomHex(t *testing.T, n int) string {
	t.Helper()
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("generate a run-scoped id: %v", err)
	}
	return hex.EncodeToString(buf)
}

// dispatch starts the fixture workflow against this run's own label and
// captures the id of the run it created — the only run its cleanup may
// cancel.
func (f *identityFixture) dispatch(t *testing.T, ctx context.Context) {
	t.Helper()
	correlation := randomHex(t, 6)
	f.evidence.CorrelationID = correlation
	run, err := f.api.Dispatch(ctx, f.repo, identityWorkflow, map[string]string{
		"runner_label":   f.label,
		"correlation_id": correlation,
	})
	if err != nil {
		t.Fatalf("dispatch %s on %s for label %s: %v", identityWorkflow, f.repo, f.label, err)
	}
	f.evidence.WorkflowRunID = run
	t.Logf("dispatched %s on %s targeting %s: run %d", identityWorkflow, f.repo, f.label, run)
	t.Cleanup(func() {
		// Asked first, since the cancellation hides whether the run had ended,
		// and with a limit of its own, so that the cancellation has its time.
		asking, asked := context.WithTimeout(context.Background(), 25*time.Second)
		stood := f.standing(asking)
		asked()
		t.Logf("cleanup: before it is cancelled, %s", stood)
		cctx, ccancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer ccancel()
		if err := f.api.Cancel(cctx, f.repo, run); err != nil {
			f.evidence.Cleanup["workflow_run"] = err.Error()
			t.Errorf("cleanup: run %d was not cancelled: %v", run, err)
		} else {
			f.evidence.Cleanup["workflow_run"] = "cancelled; before that, " + stood
		}
	})
}

// standing asks GitHub how the run and its job stand and how many jobs their
// scale set has, and tells it in words. That number tells a job that the set was
// not given from one whose message did not come.
func (f *identityFixture) standing(ctx context.Context) string {
	run := f.running(ctx)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	switch set, found, err := f.sets.SetByID(ctx, f.evidence.ScaleSetID); {
	case err != nil:
		return fmt.Sprintf("%s; GitHub did not tell how many jobs the set has: %v", run, err)
	case !found || !set.Counted:
		return run + "; GitHub gives no number of jobs for the set"
	default:
		return fmt.Sprintf("%s; the set has %d assigned", run, set.Assigned)
	}
}

func (f *identityFixture) running(ctx context.Context) string {
	number := f.evidence.WorkflowRunID
	run, err := f.api.Run(ctx, f.repo, number)
	if err != nil {
		return fmt.Sprintf("GitHub did not tell how run %d stands: %v", number, err)
	}
	said := fmt.Sprintf("run %d is %s", number, inWords(run.Status, run.Conclusion))
	jobs, err := f.api.Jobs(ctx, f.repo, number)
	if err != nil {
		return fmt.Sprintf("%s; GitHub did not tell how its job stands: %v", said, err)
	}
	for _, j := range jobs {
		said += fmt.Sprintf("; its job %s, made at %s, is %s", j.Name, j.Created.Format(time.RFC3339), inWords(j.Status, j.Conclusion))
		if !j.Completed.IsZero() {
			said += " at " + j.Completed.Format(time.RFC3339)
		}
	}
	return said
}

// inWords tells the status of a run or of a job that no runner was started for.
func inWords(status, conclusion string) string {
	switch status {
	case "completed":
		return "ended by GitHub as " + conclusion
	case "queued":
		return "still queued"
	default:
		return status
	}
}

// writeEvidence lands the artifact, and a write failure fails the run:
// evidence that was not archived is evidence that does not exist.
func (f *identityFixture) writeEvidence(t *testing.T, to evidence.Folder) {
	t.Helper()
	if f.evidence.Outcome == "incomplete" && !t.Failed() {
		f.evidence.Outcome = "passed"
	}
	if t.Failed() {
		f.evidence.Outcome = "failed"
	}
	name := fmt.Sprintf("identity-%s-%s.json", f.evidence.StartedAt.Format("20060102T150405Z"), f.evidence.CorrelationID)
	if err := to.Keep(name, f.evidence); err != nil {
		t.Error(err)
	}
}

// TestDeliveryIdentityIsStable establishes what the delivery key rests
// on: a positive message id, and a redelivery that repeats it with an
// identical content.
func TestDeliveryIdentityIsStable(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	f := newIdentityFixture(t, ctx)
	f.dispatch(t, ctx)

	first := f.awaitAssignments(t, ctx, 5*time.Minute)

	for _, a := range first {
		if a.MessageID <= 0 {
			t.Errorf("message id %d is not positive; the delivery key and the durable "+
				"cursor both rest on it", a.MessageID)
		}
		if a.JobID == "" {
			t.Errorf("assignment for run %d carries no job id; the attempt key rests on it", a.RunID)
		}
		// Recorded, not asserted: the schema stores this as a diagnostic
		// and zero is a legitimate value in a flow where announcing
		// capacity is what admits the job.
		t.Logf("runner_request_id for job %s: %d", a.JobID, a.RequestID)
	}

	// The message was never acknowledged, so polling from the same
	// cursor must hand back the same delivery.
	second := f.awaitAssignments(t, ctx, 2*time.Minute)
	if len(second) != len(first) {
		t.Fatalf("redelivery carried %d assignments; the first delivery carried %d",
			len(second), len(first))
	}
	if second[0].MessageID != first[0].MessageID {
		t.Errorf("redelivered message id = %d; want %d — an unacknowledged message must "+
			"come back under the same id or the ack state machine has no cursor",
			second[0].MessageID, first[0].MessageID)
	}
	if got, want := contents(second), contents(first); got != want {
		t.Errorf("redelivery content changed:\n got %s\nwant %s\n"+
			"the same natural key with different content is contract drift, and the "+
			"product stops the binding rather than overwriting", got, want)
	}

	// Acknowledged only now, so the fixture does not leave the message
	// pending for the next run.
	if err := f.session.DeleteMessage(ctx, second[0].MessageID); err != nil {
		t.Errorf("acknowledge the observed message: %v", err)
	}
}

func contents(as []observedJob) string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = a.content()
	}
	sort.Strings(out)
	return strings.Join(out, "; ")
}

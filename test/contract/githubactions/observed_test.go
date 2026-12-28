// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package githubactions_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
	"time"

	"github.com/actions/scaleset"
)

const (
	kindAvailable = "JobAvailable"
	kindAssigned  = "JobAssigned"
	kindStarted   = "JobStarted"
	kindCompleted = "JobCompleted"
)

// observedJob is one job message of any kind. The schema decision is
// made from recorded values, never from recalled ones.
//
// Result and RunnerName are populated on the lifecycle kinds only; a job
// that no runner ever acquired reports an empty RunnerName, which is
// itself the observation. The times are GitHub's own, and zero where it
// gives none.
type observedJob struct {
	Kind               string    `json:"kind"`
	MessageID          int       `json:"message_id"`
	Owner              string    `json:"owner"`
	Repository         string    `json:"repository"`
	JobID              string    `json:"job_id"`
	RequestID          int64     `json:"runner_request_id"`
	RunID              int64     `json:"workflow_run_id"`
	Result             string    `json:"result,omitempty"`
	RunnerName         string    `json:"runner_name,omitempty"`
	QueueTime          time.Time `json:"queue_time"`
	ScaleSetAssignTime time.Time `json:"scale_set_assign_time"`
	FinishTime         time.Time `json:"finish_time"`
	Fingerprint        string    `json:"fingerprint"`
}

// fingerprintOf digests every normalized field the product processes
// from an assignment — not a subset. A redelivery must repeat the
// delivery byte-for-byte in these terms; differing content under the
// same natural key is contract drift, and the product's rule for drift
// is to stop the binding rather than overwrite.
//
// The fields added for observation are deliberately outside it: the
// fingerprint is the redelivery contract, and widening it would change
// what counts as drift.
func (a observedJob) fingerprintOf() string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%s|%s|%d|%d",
		a.Owner, a.Repository, a.JobID, a.RequestID, a.RunID))
	return hex.EncodeToString(sum[:])
}

// observedMessage is one broker delivery: its identity, when it was
// seen, the demand the broker reported with it, and every job it
// carried. The statistic rides along because upstream calls it the
// current state of assigned work, so it is the one figure that says
// whether the set still counts a job that GitHub took back.
type observedMessage struct {
	MessageID    int           `json:"message_id"`
	ObservedAt   time.Time     `json:"observed_at"`
	AssignedJobs int           `json:"statistics_total_assigned_jobs"`
	Jobs         []observedJob `json:"jobs"`
}

// assigned returns the JobAssigned entries of one message.
func (m observedMessage) assigned() []observedJob {
	var out []observedJob
	for _, j := range m.Jobs {
		if j.Kind == kindAssigned {
			out = append(out, j)
		}
	}
	return out
}

// jobsOf gives every job of a message, in one form for the four kinds.
func jobsOf(msg *scaleset.RunnerScaleSetMessage) []observedJob {
	var out []observedJob
	add := func(kind string, b scaleset.JobMessageBase, result, runner string) {
		j := observedJob{
			Kind: kind, MessageID: msg.MessageID,
			Owner: b.OwnerName, Repository: b.RepositoryName,
			JobID: b.JobID, RequestID: b.RunnerRequestID, RunID: b.WorkflowRunID,
			Result: result, RunnerName: runner,
			QueueTime: b.QueueTime, ScaleSetAssignTime: b.ScaleSetAssignTime, FinishTime: b.FinishTime,
		}
		j.Fingerprint = j.fingerprintOf()
		out = append(out, j)
	}
	for _, j := range msg.JobAvailableMessages {
		add(kindAvailable, j.JobMessageBase, "", "")
	}
	for _, j := range msg.JobAssignedMessages {
		add(kindAssigned, j.JobMessageBase, "", "")
	}
	for _, j := range msg.JobStartedMessages {
		add(kindStarted, j.JobMessageBase, "", j.RunnerName)
	}
	for _, j := range msg.JobCompletedMessages {
		add(kindCompleted, j.JobMessageBase, j.Result, j.RunnerName)
	}
	return out
}

// record turns one broker message into evidence, whatever it carries.
// Recording happens before any decision about the message, so a kind no
// test is waiting for is still written down rather than deleted unseen.
func (f *identityFixture) record(t *testing.T, msg *scaleset.RunnerScaleSetMessage) *observedMessage {
	t.Helper()
	out := observedMessage{MessageID: msg.MessageID, ObservedAt: time.Now().UTC(), Jobs: jobsOf(msg)}
	if msg.Statistics != nil {
		out.AssignedJobs = msg.Statistics.TotalAssignedJobs
		t.Logf("message %d: assigned=%d", msg.MessageID, out.AssignedJobs)
	} else {
		t.Logf("message %d: GitHub gives no assigned number", msg.MessageID)
	}
	for _, j := range out.Jobs {
		t.Logf("%s: message=%d job=%s request=%d run=%d result=%q runner=%q",
			j.Kind, j.MessageID, j.JobID, j.RequestID, j.RunID, j.Result, j.RunnerName)
	}
	if len(out.Jobs) == 0 {
		// The client leaves out a job of a kind that it does not know.
		t.Logf("message %d: no job that is known", msg.MessageID)
	}
	f.evidence.Messages = append(f.evidence.Messages, out)
	return &out
}

// hear polls once, with so many places announced, and gives the message that
// came, or nil when the poll ended empty. A message comes again until it is
// acknowledged.
func (f *identityFixture) hear(t *testing.T, ctx context.Context, places int) *observedMessage {
	t.Helper()
	began := time.Now()
	msg, err := f.session.GetMessage(ctx, f.cursor, places)
	if err != nil {
		t.Fatalf("get message: %v", err)
	}
	if msg == nil {
		f.evidence.EmptyPolls++
		t.Logf("empty poll %d: places=%d, %s", f.evidence.EmptyPolls, places, time.Since(began).Round(time.Millisecond))
		return nil
	}
	return f.record(t, msg)
}

// acknowledge ends a message, so that the next poll goes on after it.
func (f *identityFixture) acknowledge(t *testing.T, ctx context.Context, message int) {
	t.Helper()
	f.cursor = message
	if err := f.session.DeleteMessage(ctx, message); err != nil {
		t.Fatalf("acknowledge message %d: %v", message, err)
	}
}

// awaitAssignments waits for the first message carrying assignments and
// leaves it unacknowledged, because that is what the redelivery check rests
// on. Any other message is acknowledged, so that the polls make progress.
func (f *identityFixture) awaitAssignments(t *testing.T, ctx context.Context, within time.Duration) []observedJob {
	t.Helper()
	for deadline := time.Now().Add(within); time.Now().Before(deadline); {
		m := f.hear(t, ctx, 1)
		if m == nil {
			continue
		}
		if seen := m.assigned(); len(seen) > 0 {
			return seen
		}
		f.acknowledge(t, ctx, m.MessageID)
	}
	t.Fatalf("no assignment arrived within %s; the identity contract is unmeasured", within)
	return nil
}

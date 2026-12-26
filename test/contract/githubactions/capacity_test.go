package githubactions_test

import (
	"context"
	"slices"
	"strings"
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
	url, token := target(t, envRepoURL, envRepoToken)
	repo := repoSlug(t, url)
	rest := newRESTClient(token)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	t.Cleanup(cancel)
	verifyOrganizationProbeFixtures(t, ctx, rest, repo)

	set := ensureSet(t, newWrapper(t, url, token), uniqueName(t))
	p := &capacityProbe{
		ctx:     ctx,
		session: openContractSession(t, ctx, newClient(t, url, token), set.ID, owner),
	}
	if runs := p.pollUntilQuiet(t, 0); len(runs) != 0 {
		t.Fatalf("the new scale set was given runs %v before one was dispatched", runs)
	}

	p.run = dispatchOrganizationProbe(t, ctx, rest, repo, set.Name).ID
	t.Cleanup(func() { cancelProbeRun(t, rest, repo, p.run) })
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

// repoSlug turns a repository URL into owner/repository form.
func repoSlug(t *testing.T, url string) string {
	t.Helper()
	path := strings.TrimPrefix(strings.TrimPrefix(url, "https://github.com/"), "http://github.com/")
	path = strings.Trim(path, "/")
	if strings.Count(path, "/") != 1 {
		t.Fatalf("expected a repository URL, got %q", url)
	}
	return path
}

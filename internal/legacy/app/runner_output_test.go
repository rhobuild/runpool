package app

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

type fakeWaiter struct {
	exit    int64
	waitErr error
	// deadline captures the wait context's bound, which is where the
	// tier's ceiling — or what a lease has left of it — must arrive.
	deadline time.Time
	// outputRead says that something asked for the capsule's output.
	outputRead bool
}

func (f *fakeWaiter) WaitExit(ctx context.Context, _ string) (int64, error) {
	if d, ok := ctx.Deadline(); ok {
		f.deadline = d
	}
	return f.exit, f.waitErr
}

// TailLogs is on no interface of this package, and stays on the fake so
// that TestAFailedRunnerIsLoggedWithoutItsOutput notices the day it is.
func (f *fakeWaiter) TailLogs(context.Context, string, int) (string, error) {
	f.outputRead = true
	return "", nil
}

// TestAFailedRunnerIsLoggedWithoutItsOutput: a job can write to its
// capsule's output, and the threat model says that the controller never
// reads the output of a capsule whose runner has been authorized to start.
// The cases are the ways a started runner fails: served or adopted, by its
// exit or by a wait that breaks.
func TestAFailedRunnerIsLoggedWithoutItsOutput(t *testing.T) {
	for _, tc := range []struct {
		name    string
		adopted bool
		wait    *fakeWaiter
		logged  string
	}{
		{name: "served, exits non-zero", wait: &fakeWaiter{exit: 7}, logged: "exit=7"},
		{name: "served, wait fails", wait: &fakeWaiter{waitErr: errors.New("daemon lost")}, logged: "daemon lost"},
		{name: "adopted, exits non-zero", adopted: true, wait: &fakeWaiter{exit: 7}, logged: "adopted capsule released"},
		{name: "adopted, wait fails", adopted: true, wait: &fakeWaiter{waitErr: errors.New("daemon lost")}, logged: "daemon lost"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, 1)
			var written strings.Builder
			log := slog.New(slog.NewTextHandler(&written, nil))
			h.srv.executor.log, h.srv.reconciler.log = log, log

			if tc.adopted {
				h.srv.executor.capsule = &fakeCapsule{}
				h.srv.executor.waiter = tc.wait
				h.bind.gh = &fakeRegistry{}
				if err := h.deliver(demand("job-adopted", "app", 42)); err != nil {
					t.Fatal(err)
				}
				lease, _ := leaseFor(t, h, "job-adopted")
				h.srv.reconciler.adopt(h.bind, lease, "adopted-runner")
				<-h.srv.ownership.wait()
			} else {
				runFaulted(t, h, &fakeCapsule{}, &fakeRegistry{}, tc.wait, "job-served")
			}

			if !strings.Contains(written.String(), tc.logged) {
				t.Errorf("the log does not say how the runner ended; want %q in:\n%s", tc.logged, &written)
			}
			if tc.wait.outputRead {
				t.Error("the controller read the output of a capsule whose runner had started")
			}
		})
	}
}

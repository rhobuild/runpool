package app

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/rhobuild/runpool/v2/internal/githubactions"
	"github.com/rhobuild/runpool/v2/internal/legacy/store"

	"github.com/rhobuild/runpool/v2/internal/assignment"
)

// gatedSession reports when its Close begins and then holds until the
// test releases it. What it measures is overlap: with every session
// closing under one budget the starts all arrive before any release,
// and a shutdown that closed one session at a time can only present
// one start at a time.
type gatedSession struct {
	started chan<- string
	release <-chan struct{}
	key     string
}

func (g *gatedSession) Receive(context.Context) (*githubactions.Message, error)        { return nil, nil }
func (g *gatedSession) Acknowledge(context.Context, assignment.SourceDeliveryID) error { return nil }
func (g *gatedSession) SetCapacity(int)                                                {}
func (g *gatedSession) Assigned() int                                                  { return 0 }
func (g *gatedSession) Close(ctx context.Context) error {
	g.started <- g.key
	select {
	case <-g.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// The deployment's stop grace period is sized against drain plus one
// session-close budget, so the closes have to overlap: a shutdown that
// closed sessions one after another would owe the platform a bound that
// grows with the binding count, and no grace period an operator chose
// would keep holding it.
func TestSessionsCloseTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := make(chan string, 3)
		release := make(chan struct{})
		defer close(release)

		s := &bindingSupervisor{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		for _, key := range []assignment.BindingKey{"a", "b", "c"} {
			s.bindings = append(s.bindings, &binding{
				key:     key,
				session: &gatedSession{started: started, release: release, key: string(key)},
			})
		}
		// A binding whose loop never opened a session has nothing to close;
		// it must be skipped, not dereferenced.
		s.bindings = append(s.bindings, &binding{key: "never-opened"})

		done := make(chan struct{})
		go func() { s.closeSessions(); close(done) }()

		synctest.Wait()
		if got := len(started); got != 3 {
			t.Fatalf("after %d of 3 closes began no further close arrived; "+
				"sessions are closing one at a time", got)
		}
		// All three are in flight at once; releasing them ends the shutdown.
		select {
		case <-done:
			t.Fatal("closeSessions returned while sessions were still closing")
		default:
		}
	})
}

// countingRemover is the daemon's removal surface, succeeding and
// counting: the abandonment test needs to see zero removals, and its
// mutation half needs to see some.
type countingRemover struct{ calls atomic.Int64 }

func (c *countingRemover) RemoveOwnedContainer(context.Context, string, assignment.InstanceID, assignment.LeaseID) error {
	c.calls.Add(1)
	return nil
}
func (c *countingRemover) RemoveOwnedNetwork(context.Context, string, assignment.InstanceID, assignment.LeaseID) error {
	c.calls.Add(1)
	return nil
}
func (c *countingRemover) RemoveOwnedVolume(context.Context, string, assignment.InstanceID, assignment.LeaseID) error {
	c.calls.Add(1)
	return nil
}

// Once the drain window has elapsed the successor's adoption owns
// recovery, and the failures still arriving in this process are the
// shutdown itself, which ended the waits.
// Recovery acting on them would rewrite a running lease to cleaning and
// hand the next start a failure to dismantle instead of a capsule to
// adopt, so with the abandonment marked it must leave the lease exactly
// as it is.
func TestDrainExpiryAbandonsRecovery(t *testing.T) {
	h := newHarness(t, 1)
	remover := &countingRemover{}
	h.useRemover(remover)
	// Nothing resumes an abandoned controller, so the recovery that acts
	// is the one of the next start, on the same store.
	next := newHarnessOnStore(t, h.store, 1)
	next.useRemover(remover)
	if err := h.deliver(demand("job-abandoned", "app", 41)); err != nil {
		t.Fatal(err)
	}
	lease, _ := leaseFor(t, h, "job-abandoned")
	if err := h.store.Tx(t.Context(), func(tx *store.Tx) error {
		id, err := tx.PlanResource(lease.ID, store.ResourceContainer, store.ResourceRoleCapsule, "runpool-runner-abandoned")
		if err != nil {
			return err
		}
		return tx.MarkResourcePresent(id, "abandoned-1")
	}); err != nil {
		t.Fatal(err)
	}
	before := reloadLease(t, h, lease.ID).State

	h.srv.ownership.abandonUnfinished()
	if err := h.srv.executor.recoverCapsuleFailure(t.Context(), h.bind, lease.ID, assignment.NoObservation); err != nil {
		t.Fatalf("abandoned recovery reported an error: %v", err)
	}
	if got := reloadLease(t, h, lease.ID).State; got != before {
		t.Fatalf("lease moved from %s to %s during abandonment; it must be left as it is", before, got)
	}
	if n := remover.calls.Load(); n != 0 {
		t.Fatalf("abandonment removed %d objects; it must dismantle nothing", n)
	}

	// The mutation half: the same call without the abandonment is the
	// destructive path, so the assertions above are proven able to fail.
	if err := next.srv.executor.recoverCapsuleFailure(t.Context(), next.bind, lease.ID, assignment.NoObservation); err != nil {
		t.Fatalf("live recovery failed: %v", err)
	}
	if got := reloadLease(t, h, lease.ID).State; got == before {
		t.Fatalf("live recovery left the lease in %s; the test cannot observe the destructive path", got)
	}
	if remover.calls.Load() == 0 {
		t.Fatal("live recovery removed nothing; the test cannot observe the destructive path")
	}
}

// The flag is raised by the drain window elapsing and by nothing else: a
// clean drain hands the sessions a quiet shutdown, and recovery keeps
// acting until the window is genuinely spent.
func TestDrainWindowExpiryMarksAbandonment(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, 1)
		h.srv.ownership.addActive() // a capsule goroutine that never finishes
		defer h.srv.ownership.activeDone()
		start := time.Now()
		if err := h.srv.drain(); err != nil {
			t.Fatal(err)
		}
		if !h.srv.ownership.isAbandoning() {
			t.Fatal("the drain window elapsed and abandonment was not marked")
		}
		if took := time.Since(start); took != DrainTimeout+LeaseStopBudget {
			t.Errorf("a goroutine that never ends held the drain for %v; want %v", took, DrainTimeout+LeaseStopBudget)
		}
		if room := ShutdownBudget - LoopStopBudget - SessionCloseBudget; room < DrainTimeout+LeaseStopBudget {
			t.Errorf("the shutdown budget leaves %v for the leases; they can take %v", room, DrainTimeout+LeaseStopBudget)
		}

		clean := newHarness(t, 1)
		if err := clean.srv.drain(); err != nil {
			t.Fatal(err)
		}
		if clean.srv.ownership.isAbandoning() {
			t.Fatal("a clean drain marked abandonment")
		}
	})
}

// silent is a party that never answers. The call ends a moment after its
// caller gives up.
type silent struct{ *fakeRegistry }

const moment = time.Second

func (silent) WaitExit(ctx context.Context, _ string) (int64, error) {
	<-ctx.Done()
	time.Sleep(moment)
	return 0, ctx.Err()
}

func (silent) GenerateJITConfig(ctx context.Context, _ int, _, _ string) (githubactions.JITConfig, error) {
	<-ctx.Done()
	time.Sleep(moment)
	return githubactions.JITConfig{}, ctx.Err()
}

// stuck is a daemon that does not finish a removal.
type stuck struct{ countingRemover }

func (*stuck) RemoveOwnedContainer(ctx context.Context, _ string, _ assignment.InstanceID, _ assignment.LeaseID) error {
	<-ctx.Done()
	time.Sleep(moment)
	return ctx.Err()
}

// TestAbandonmentEndsWhatTheDrainLeft: serve closes its store and its
// clients when it returns, so no goroutine of a lease may still be using
// them. One waits on the daemon for as long as a job lasts, and one can
// wait on GitHub for a quarter of an hour. Ending them is no failure of
// the job: the lease stays as it is, for the next start to adopt. A removal
// that it cuts leaves the lease in quarantine, which the next start resolves.
func TestAbandonmentEndsWhatTheDrainLeft(t *testing.T) {
	for name, tc := range map[string]struct {
		gh     provider
		waiter runtimeWaiter
		adopt  bool
		stuck  bool
		state  store.LeaseState
		quiet  bool
	}{
		"while GitHub is asked for a runner": {gh: silent{}, waiter: silent{}, state: store.LeaseProvisioning},
		"while the job runs":                 {gh: &fakeRegistry{}, waiter: silent{}, state: store.LeaseWorkloadRunning, quiet: true},
		"while an adopted job runs":          {gh: &fakeRegistry{}, waiter: silent{}, adopt: true, state: store.LeaseReserved, quiet: true},
		"while a capsule is removed":         {gh: &fakeRegistry{}, waiter: &fakeWaiter{}, stuck: true, state: store.LeaseQuarantined},
		"while an adopted one is removed":    {gh: &fakeRegistry{}, waiter: &fakeWaiter{}, adopt: true, stuck: true, state: store.LeaseQuarantined},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t, 1)
				remover := &countingRemover{}
				h.useRemover(remover)
				if tc.stuck {
					h.useRemover(&stuck{})
				}
				var written strings.Builder
				log := slog.New(slog.NewTextHandler(&written, nil))
				h.srv.executor.log, h.srv.reconciler.log = log, log
				h.srv.executor.capsule, h.srv.executor.waiter, h.bind.gh = &fakeCapsule{}, tc.waiter, tc.gh
				if err := h.deliver(demand("job-live", "app", 42)); err != nil {
					t.Fatal(err)
				}
				lease, _ := leaseFor(t, h, "job-live")
				if tc.adopt {
					h.inStore(func(tx *store.Tx) error {
						id, err := tx.PlanResource(lease.ID, store.ResourceContainer, store.ResourceRoleCapsule, "adopted-runner")
						if err != nil {
							return err
						}
						return tx.MarkResourcePresent(id, "adopted-runner")
					})
					h.srv.reconciler.adopt(h.bind, lease, "adopted-runner")
				} else {
					h.srv.ownership.addActive()
					go func() {
						defer h.srv.ownership.activeDone()
						h.srv.executor.runCapsule(h.bind, lease)
					}()
				}
				synctest.Wait()

				start := time.Now()
				if err := h.srv.drain(); err != nil {
					t.Fatal(err)
				}
				if took, want := time.Since(start), DrainTimeout+moment; took != want {
					t.Errorf("the drain took %v; want %v: the window, and what each wait needs to end", took, want)
				}
				if got := reloadLease(t, h, lease.ID).State; got != tc.state {
					t.Errorf("the lease is %s; want it left %s", got, tc.state)
				}
				if n := remover.calls.Load(); n != 0 {
					t.Errorf("%d objects were removed; want none", n)
				}
				if tc.quiet && strings.Contains(written.String(), "level=ERROR") {
					t.Errorf("the end of the drain is told as an error:\n%s", &written)
				}
			})
		})
	}
}

// TestStopGracePeriodHoldsTheWholeShutdown: shutdown waits out the serve
// loops, spends the drain window in full whenever work is in flight, and
// then closes every message session under one shared budget — so the
// deployment's stop grace period must exceed them all. Comparing
// against a subset of the terms is how a bound comes to describe less
// than the process actually does. When it does not, the platform's
// SIGKILL lands first, the deferred closes never run, and every restart
// with a live job leaves the broker holding a session the next start
// waits out as a conflict.
func TestStopGracePeriodHoldsTheWholeShutdown(t *testing.T) {
	raw, err := os.ReadFile("../../../deploy/compose/compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var compose struct {
		Services map[string]struct {
			StopGracePeriod string `yaml:"stop_grace_period"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(raw, &compose); err != nil {
		t.Fatal(err)
	}
	controller, ok := compose.Services["controller"]
	if !ok || controller.StopGracePeriod == "" {
		t.Fatal("deploy/compose/compose.yaml declares no stop_grace_period for the controller")
	}
	grace, err := time.ParseDuration(controller.StopGracePeriod)
	if err != nil {
		// Unreadable is a failure, not a zero: a form this cannot parse
		// must not pass with a grace period of no seconds.
		t.Fatalf("stop_grace_period %q is not a duration: %v", controller.StopGracePeriod, err)
	}
	if grace <= ShutdownBudget {
		t.Fatalf("stop_grace_period %s does not hold the %s shutdown "+
			"(%s waiting for the loops + %s drain + %s ending the leases + %s session close); "+
			"the platform kills the controller before it closes its sessions",
			grace, ShutdownBudget, LoopStopBudget, DrainTimeout, LeaseStopBudget, SessionCloseBudget)
	}
}

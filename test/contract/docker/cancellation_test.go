// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package dockercontract

import (
	"context"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/assignment"
	"github.com/rhobuild/runpool/v2/internal/engine"
)

// TestCleanupSurvivesCancellation is why RunTask holds its own deadline:
// a cancelled job must not cancel its own cleanup, or every timeout
// leaks a helper container until some later sweep.
func TestCleanupSurvivesCancellation(t *testing.T) {
	c, instance := client(t)

	var cleanup error
	c.OnCleanupError(func(_ string, err error) { cleanup = err })

	// The job is cancelled once its helper runs. Before that there is nothing to
	// leave behind, and no fixed time says when it is there. The limit is under the
	// minute that the test of a planted fault has.
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	ran := make(chan bool, 1)
	go func() {
		ran <- until(ctx, func() bool {
			all, err := c.ListOwnedContainers(ctx, assignment.InstanceID(instance))
			return err == nil && len(all) == 1 && all[0].Running
		})
		cancel()
	}()
	_, _, err := c.RunTask(ctx, engine.ContainerSpec{
		Name:   instance + "-cancelled",
		Image:  busybox,
		Cmd:    []string{"sleep", "300"},
		Labels: labels(instance, "lease-cancelled", "task", "helper"),
	})
	cancel()
	if !<-ran {
		t.Fatalf("the helper never ran, so nothing was cancelled: %v", err)
	}
	if err == nil {
		t.Fatal("a task outliving its context should fail")
	}
	if cleanup != nil {
		t.Errorf("the removal deadline is not independent of the job context: %v", cleanup)
	}

	// The helper is gone despite the cancellation.
	left, err := c.ListOwnedContainers(t.Context(), assignment.InstanceID(instance))
	if err != nil {
		t.Fatalf("list after cancellation: %v", err)
	}
	if len(left) != 0 {
		t.Errorf("%d helper(s) left behind after a cancelled task: %+v", len(left), left)
	}
}

// TestExecHonoursItsContext: an exec ends when its context ends.
//
// Nothing in the Docker API cancels a running exec. The command keeps
// running inside the container, and the client's only lever is the
// hijacked connection it is reading from — so the deadline is honoured
// by closing that connection, not by the daemon. Compilation cannot say
// whether that wiring survived, and the callers that depend on it are
// the ones nothing else proceeds past: the launch goroutine the drain
// counts, and the reconciliation pass every later pass queues behind. An
// exec that outlives its context there is an unbounded shutdown.
func TestExecHonoursItsContext(t *testing.T) {
	c, instance := client(t)
	id, err := c.CreateContainer(t.Context(), engine.ContainerSpec{
		Name:   instance + "-exec-ctx",
		Image:  busybox,
		Cmd:    []string{"sleep", "300"},
		Labels: labels(instance, "lease-exec-ctx", "task", "helper"),
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { mustRemoveContainer(t, c, t.Context(), id) })
	if err := c.StartContainer(t.Context(), id); err != nil {
		t.Fatalf("start: %v", err)
	}

	// The context ends once the command runs. Before that there is no connection to
	// close, and an exec that never began says nothing of one that did.
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	ended := make(chan time.Time, 1)
	go func() {
		defer close(ended)
		if until(ctx, func() bool {
			code, _, err := c.Exec(ctx, id, []string{"test", "-e", "/began"})
			return err == nil && code == 0
		}) {
			ended <- time.Now()
		}
		cancel()
	}()
	_, _, err = c.Exec(ctx, id, []string{"sh", "-c", "touch /began && exec sleep 30"})
	cancel()
	at, began := <-ended
	if !began {
		t.Fatalf("the command never ran, so nothing was cut short: %v", err)
	}
	if err == nil {
		t.Error("exec returned no error after its context ended; the caller cannot tell it was cut short")
	}
	// Ten seconds is a third of the command. A looser window would let a return
	// that owes nothing to the context pass for one that does.
	if elapsed := time.Since(at); elapsed > 10*time.Second {
		t.Fatalf("exec returned %v after its context ended; it is bounded by the command, not the caller", elapsed)
	}
}

// until asks until it is so, or the context ends.
func until(ctx context.Context, so func() bool) bool {
	for ctx.Err() == nil {
		if so() {
			return true
		}
		select {
		case <-ctx.Done():
		case <-time.After(20 * time.Millisecond):
		}
	}
	return false
}

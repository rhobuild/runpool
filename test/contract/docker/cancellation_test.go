// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package dockercontract

import (
	"context"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/assignment"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/engine/docker"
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
		ran <- helperRuns(ctx, c, assignment.InstanceID(instance))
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

// helperRuns waits until the one container of an instance runs, or the job ends.
func helperRuns(ctx context.Context, c *docker.Client, instance assignment.InstanceID) bool {
	for ctx.Err() == nil {
		if all, err := c.ListOwnedContainers(ctx, instance); err == nil && len(all) == 1 && all[0].Running {
			return true
		}
		select {
		case <-ctx.Done():
		case <-time.After(20 * time.Millisecond):
		}
	}
	return false
}

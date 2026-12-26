// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package dockercontract

import (
	"context"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// TestOOMState: a container of which the kernel ended a process for its memory says
// so while it runs and once it has stopped. Its exit code says 137 for that and for a
// SIGKILL of anybody.
//
// The process that is ended is not the first of the container. Docker learns of it
// from containerd, which reads a counter in the cgroup, and systemd removes a cgroup
// as soon as nobody is in it: of a container that ends whole, the notice may be lost.
func TestOOMState(t *testing.T) {
	c, instance := client(t)
	const memory = 64 << 20
	id, err := c.CreateContainer(t.Context(), engine.ContainerSpec{
		Name:  instance + "-oom",
		Image: busybox,
		// The memory is that of the process, and is free again when it ends.
		Cmd: []string{"sh", "-c", `sh -c 'echo 1000 > /proc/self/oom_score_adj && exec dd if=/dev/zero of=/dev/null bs=128M count=1'
			code=$?
			until test -e /end; do sleep 0.1; done
			exit $code`},
		Labels:          labels(instance, "lease-oom", "task", "helper"),
		MemoryBytes:     memory,
		MemorySwapBytes: memory,
		PIDsLimit:       64,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { mustRemoveContainer(t, c, t.Context(), id) })
	// An adapter that always says it would pass all the rest.
	if state, err := c.ContainerStatus(t.Context(), id); err != nil || state != (engine.ContainerState{Status: engine.StatusCreated}) {
		t.Fatalf("before it starts it is %+v: %v", state, err)
	}
	if err := c.StartContainer(t.Context(), id); err != nil {
		t.Fatalf("start: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	var state engine.ContainerState // the last one that the engine gave
	in := func(want engine.ContainerState) bool {
		return until(ctx, func() bool {
			if now, err := c.ContainerStatus(ctx, id); err == nil {
				state = now
			}
			return state == want
		})
	}
	if !in(engine.ContainerState{Status: engine.StatusRunning, OOMKilled: true}) {
		t.Fatalf("with a process that the kernel ended for its memory it is %+v", state)
	}
	if code, out, err := c.Exec(ctx, id, []string{"touch", "/end"}); err != nil || code != 0 {
		t.Fatalf("let it end: exit %d, %v: %s", code, err, out)
	}
	if want := (engine.ContainerState{Status: engine.StatusExited, ExitCode: 137, OOMKilled: true}); !in(want) {
		t.Fatalf("once it has stopped it is %+v; want %+v", state, want)
	}
}

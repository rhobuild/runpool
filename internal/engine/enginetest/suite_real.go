// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// RealSuite holds an engine to what the port promises and only a real one can
// break. A container of the fake is a function, with no kernel under it and
// nothing beside it, so an answer of the fake would say nothing: the guest finds
// no process there, not even its own, and fails.
func RealSuite(t *testing.T, on func(t *testing.T, judge func(t *testing.T, h Host))) {
	each(t, on, map[string]func(*testing.T, Host){
		"shows a container its own cgroups alone": showsItsOwnCgroups,
		"runs no health check of an image":        runsNoHealthCheck,
	})
}

// withEachRights starts the same guest once with each rights that a container has.
func (h Host) withEachRights(t *testing.T, image string, does ...string) (ids map[engine.Rights]string) {
	t.Helper()
	none, gateway, job := h.proof("none", does...), h.gateway("runner"), h.proof("job", does...)
	gateway.Program = none.Program
	job.Rights, job.Wall = engine.RightsJob, engine.WallNone
	ids = map[engine.Rights]string{}
	for _, c := range []engine.Container{none, gateway, job} {
		c.Image = image
		c.Limits.Stop = time.Minute // a slow machine is no reason to kill it
		ids[c.Rights] = h.start(t, c)
	}
	return ids
}

// Most engines show this by themselves, and there it holds whatever the adapter
// asks. It refuses an adapter that forgets to ask where the engine is set to show
// the cgroups of the machine.
func showsItsOwnCgroups(t *testing.T, h Host) {
	for rights, id := range h.withEachRights(t, h.Image, "reads", "proc/self/cgroup") {
		if state := h.wait(t, id); state.Code != 0 {
			t.Fatalf("with the rights %q the guest could not read its cgroups: %+v", rights, state)
		}
		if seen := h.said(t, id, time.Time{}); !ownCgroups(seen) {
			t.Errorf("with the rights %q a container sees %q", rights, seen)
		}
	}
}

// ownCgroups judges the lines of /proc/self/cgroup. The kernel writes the path
// from what the container sees as the root, so its own cgroup is the root itself.
func ownCgroups(lines []string) bool {
	return len(lines) > 0 && !slices.ContainsFunc(lines, func(line string) bool { return !strings.HasSuffix(line, ":/") })
}

// No time says that a check does not come. So those that are judged watch from
// before the guest with a check begins until it saw its own.
func runsNoHealthCheck(t *testing.T, h Host) {
	ids := h.withEachRights(t, h.Checked, "watches")
	for _, id := range ids {
		h.hearsReady(t, id)
	}
	if code := h.Bare(t, h.Checked, "watches"); code != spoken {
		t.Fatalf("with nothing said the guest ended with %d and saw no health check, so the case would judge nothing", code)
	}
	for rights, id := range ids {
		if err := h.Engine.Stop(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if state := h.wait(t, id); state.Code != 0 {
			t.Errorf("with the rights %q the guest ended with %+v; %d says that it saw a health check", rights, state, spoken)
		}
	}
}

// GuestCheck is the argument with which Guest is the health check of an image.
const GuestCheck = "is well"

// watch looks for a health check among the processes of its container until it is
// told to stop, or for two minutes where nobody tells it. It has to see its own
// process: one that sees none knows nothing of the others.
func watch(ctx context.Context, files fs.FS, stop <-chan struct{}) (found bool, err error) {
	itself, enough := false, time.After(2*time.Minute)
	for watching := true; watching; {
		all, err := fs.Glob(files, "proc/[0-9]*/cmdline")
		if err != nil {
			return false, err
		}
		for _, one := range all {
			text, err := fs.ReadFile(files, one)
			if err != nil {
				continue // it ended meanwhile
			}
			words := strings.Split(strings.TrimSuffix(string(text), "\x00"), "\x00")
			if slices.Equal(words, []string{GuestPath, GuestCheck}) {
				return true, nil
			}
			itself = itself || words[0] == GuestPath
		}
		select {
		case <-time.After(20 * time.Millisecond):
		case <-stop:
			watching = false
		case <-enough:
			watching = false
		case <-ctx.Done():
			return false, context.Cause(ctx)
		}
	}
	if !itself {
		return false, errors.New("the guest sees no process, not even its own")
	}
	return false, nil
}

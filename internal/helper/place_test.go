// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"os/exec"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// TestTheUserOfTheImageHasTheCacheAndHisFiles: a new volume is root's, and so is what the
// controller copied. A stop ends the delivery.
func TestTheUserOfTheImageHasTheCacheAndHisFiles(t *testing.T) {
	stopped, stop := context.WithCancelCause(t.Context())
	stop(errors.New("stopped"))
	for _, test := range []struct {
		ctx        context.Context
		cache, why string
		want       map[string]string
	}{
		{t.Context(), "/cache", "<nil>", map[string]string{"/home": "1001:123", "/home/a": "1001:123", "/cache": "1001:123"}},
		{t.Context(), "", "<nil>", map[string]string{"/home": "1001:123", "/home/a": "1001:123"}},
		{stopped, "/cache", "the files of the profile: stopped", map[string]string{}},
	} {
		p, owners := rooted(t)
		put(t, p.root+"/cgroup.procs", "1\n", 0o644)
		put(t, p.root+"/cgroup.controllers", "memory\n", 0o644)
		p.cgroup, p.names, p.route = p.root, put(t, p.root+"/resolv.conf", "", 0o644), func(netip.Addr) error { return nil }
		o := protocol.Order{Cache: test.cache, Files: []protocol.File{given(t, "/home/a", inFile)}}
		if err := p.prepare(test.ctx, o, identity{home: "/home", user: 1001, group: 123}); fmt.Sprint(err) != test.why || !maps.Equal(owners, test.want) {
			t.Errorf("it gives %v and says %v; want %v and %s", owners, err, test.want, test.why)
		}
	}
}

// TestTheEndOfAnOrphanIsReallyTaken: it then is no process any more.
func TestTheEndOfAnOrphanIsReallyTaken(t *testing.T) {
	orphan := exec.Command(stage(t, "run.sh") + "/run.sh")
	orphan.Env = []string{"ACT=end with 7"}
	if err := orphan.Start(); err != nil {
		t.Fatal(err)
	}
	pid, reaps := orphan.Process.Pid, Capsule{}.watcher(0, 0).reap
	if err := within(t, func() error { return untilGone(pid, func() error { reaps(pid); return nil }) }); err != nil {
		t.Error(err)
	}
}

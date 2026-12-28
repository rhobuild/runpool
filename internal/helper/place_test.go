// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// TestTheUserOfTheImageHasTheCacheAndHisFiles: a new volume is root's, and so is what the
// controller copied.
func TestTheUserOfTheImageHasTheCacheAndHisFiles(t *testing.T) {
	stopped, stop := context.WithCancelCause(t.Context())
	stop(errors.New("stopped"))
	for name, test := range map[string]struct {
		ctx   context.Context
		cache string
		why   string
		want  map[string]string
	}{
		"with a cache":        {t.Context(), "/cache", "", map[string]string{"/home": "1001:123", "/home/a": "1001:123", "/cache": "1001:123"}},
		"with none":           {t.Context(), "", "", map[string]string{"/home": "1001:123", "/home/a": "1001:123"}},
		"when it has to stop": {stopped, "/cache", "the files of the profile: stopped", map[string]string{}},
	} {
		p, owners := rooted(t)
		put(t, p.root+"/cgroup.procs", "1\n", 0o644)
		put(t, p.root+"/cgroup.controllers", "memory\n", 0o644)
		p.cgroup, p.names, p.route = p.root, put(t, p.root+"/resolv.conf", "", 0o644), func(netip.Addr) error { return nil }
		o := protocol.Order{Cache: test.cache, Files: []protocol.File{given(t, "/home/a", inFile)}}
		if err := p.prepare(test.ctx, o, identity{home: "/home", user: 1001, group: 123}); fmt.Sprint(err) != cmp.Or(test.why, "<nil>") {
			t.Errorf("%s it says %v, and not %q", name, err, test.why)
		}
		if !maps.Equal(owners, test.want) {
			t.Errorf("%s it gives %v, and not %v", name, owners, test.want)
		}
	}
}

// TestTheEndOfAnOrphanIsReallyTaken: it then is no process any more.
func TestTheEndOfAnOrphanIsReallyTaken(t *testing.T) {
	orphan := exec.Command(stage(t, "run.sh") + "/run.sh")
	orphan.Env = []string{"ACT=end"}
	if err := orphan.Start(); err != nil {
		t.Fatal(err)
	}
	pid, reaps := orphan.Process.Pid, Capsule{}.watcher(0, 0).reap
	if err := within(t, func() error { return untilGone(pid, func() error { reaps(pid); return nil }) }); err != nil {
		t.Error(err)
	}
}

func TestTheHelperStartsAgainWithNoVariable(t *testing.T) {
	refused := errors.New("refused")
	calls := 0
	again := func(program string, arguments, environment []string) error {
		calls++
		if self, err := os.Executable(); err != nil || program != self || !slices.Equal(arguments, os.Args) || len(environment) > 0 {
			t.Errorf("it starts %q with %q and %q, %v", program, arguments, environment, err)
		}
		return refused
	}
	if err := WithoutEnvironment([]string{"GODEBUG=madvdontneed=1"}, again); calls != 1 || !errors.Is(err, refused) {
		t.Errorf("with a variable it starts %d times, %v", calls, err)
	}
	if err := WithoutEnvironment(nil, again); calls != 1 || err != nil {
		t.Errorf("with none it starts once more, %v", err)
	}
}

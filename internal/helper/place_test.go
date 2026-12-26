// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// TestTheCacheIsOfTheUserOfTheImage: a new volume is root's.
func TestTheCacheIsOfTheUserOfTheImage(t *testing.T) {
	for cache, want := range map[string][]string{"/cache": {"/cache is of 1001 and 123"}, "": nil} {
		root := t.TempDir()
		put(t, root+"/cgroup.procs", "1\n", 0o644)
		put(t, root+"/cgroup.controllers", "memory\n", 0o644)
		put(t, root+"/resolv.conf", "", 0o644)
		var got []string
		p := place{
			cgroup: root, names: root + "/resolv.conf",
			route: func(netip.Addr) error { return nil },
			chown: func(path string, user, group int) error {
				got = append(got, fmt.Sprint(path, " is of ", user, " and ", group))
				return nil
			},
		}
		if err := p.prepare(protocol.Order{Cache: cache}, identity{user: 1001, group: 123}); err != nil {
			t.Error(err)
		}
		if !slices.Equal(got, want) {
			t.Errorf("with the cache %q, %q, and not %q", cache, got, want)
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

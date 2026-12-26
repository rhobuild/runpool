// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package enginetest

import (
	"context"
	"io"
	"io/fs"
	"maps"
	"strings"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/engine"
)

// TestWhoseCgroupsAContainerSees judges what Linux writes in /proc/self/cgroup.
func TestWhoseCgroupsAContainerSees(t *testing.T) {
	const container = "docker/6a7e58bf04da301ab0a9fffe1a39cf21b78e749a80cc5196b05bd4ba863477fb"
	for _, test := range []struct {
		name, text string
		own        bool
	}{
		{"its own", "0::/", true},
		{"its own, by the first version", "12:cpu,cpuacct:/\n1:name=systemd:/\n0::/", true},
		{"those of the machine", "0::/" + container, false},
		{"those of the machine in one line", "12:cpu,cpuacct:/\n1:name=systemd:/" + container + "\n0::/", false},
		{"those of a neighbour", "0::/../" + container, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if own := ownCgroups(strings.Split(test.text, "\n")); own != test.own {
				t.Errorf("%q is taken for its own: %t", test.text, own)
			}
		})
	}
	if ownCgroups(nil) {
		t.Error("no line at all is taken for its own")
	}
}

// proc is what Linux shows of itself, and one more process from a moment on.
type proc struct {
	files fstest.MapFS
	from  time.Time
}

func (p proc) Open(name string) (fs.File, error) {
	files := maps.Clone(p.files)
	if time.Now().Before(p.from) {
		delete(files, "proc/23/cmdline")
	}
	return files.Open(name)
}

// TestTheRealSuitePassesAnEngineThatKeepsIt: its guest has the files that Linux
// would show it, and the engine is slow with its checks. No engine that breaks a
// promise is tried here.
func TestTheRealSuitePassesAnEngineThatKeepsIt(t *testing.T) {
	shown := func() fstest.MapFS {
		return fstest.MapFS{"proc/self/cgroup": {Data: []byte("0::/\n")}, "proc/1/cmdline": {Data: []byte(GuestPath + "\x00watches\x00")}}
	}
	RealSuite(t, func(t *testing.T, judge func(*testing.T, Host)) {
		bubble(t, Machine(), func(t *testing.T, e *Engine, h Host) {
			h.Image = e.Add(engine.Image{}, map[string]Program{GuestPath: func(ctx context.Context, p Process) int {
				p.Files = shown()
				return Guest(ctx, p)
			}})
			h.Checked = h.Image
			h.Bare = func(t *testing.T, _ string, does ...string) int {
				files := proc{shown(), time.Now().Add(30 * time.Second)}
				files.files["proc/23/cmdline"] = &fstest.MapFile{Data: []byte(GuestPath + "\x00" + GuestCheck + "\x00")}
				return Guest(t.Context(), Process{Arguments: does, Out: io.Discard, Errors: io.Discard, Files: files})
			}
			judge(t, h)
		})
	})
}

func TestTheGuestSeesAHealthCheck(t *testing.T) {
	itself, check := GuestPath+"\x00watches\x00", GuestPath+"\x00"+GuestCheck+"\x00"
	for _, test := range []struct {
		name  string
		files map[string]string
		code  int
	}{
		{"that runs", map[string]string{"proc/1/cmdline": itself, "proc/23/cmdline": check}, spoken},
		{"only where there is one", map[string]string{"proc/1/cmdline": itself, "proc/23/cmdline": "/bin/sh\x00-c\x00" + GuestCheck + "\x00"}, 0},
		{"where it sees no process", nil, 1}, // as on the fake
		{"where it sees others and not itself", map[string]string{"proc/23/cmdline": "/bin/sh\x00"}, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				files := fstest.MapFS{}
				for name, text := range test.files {
					files[name] = &fstest.MapFile{Data: []byte(text)}
				}
				if code := Guest(t.Context(), Process{Arguments: []string{"watches"}, Out: io.Discard, Errors: io.Discard, Files: files}); code != test.code {
					t.Errorf("it ended with %d, want %d", code, test.code)
				}
			})
		})
	}
}

// TestTheHealthCheckLastsLongEnough: the guest looks 50 times in a second.
func TestTheHealthCheckLastsLongEnough(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		if code := Guest(t.Context(), Process{Arguments: []string{GuestCheck}}); code != 0 || time.Since(began) < time.Second {
			t.Errorf("a health check ended with %d after %s", code, time.Since(began))
		}
	})
}

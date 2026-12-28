// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

func put(t *testing.T, path, text string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTheProcessesLeaveBeforeTheLimitsAreGiven(t *testing.T) {
	for _, test := range []struct {
		name, held, controllers, refused string
		written                          []string
	}{
		{"all is there", "1\n17\n", "cpu memory pids\n", "", []string{"runpool/cgroup.procs=1", "runpool/cgroup.procs=17", "cgroup.subtree_control=+cpu +memory +pids"}},
		{"there is no controller", "1\n", "\n", "", []string{"runpool/cgroup.procs=1"}},
		{"it is the cgroup of the machine", "0\n0\n1\n", "memory\n", "", nil},
		{"the kernel moves no process", "1\n", "memory\n", "runpool/cgroup.procs", nil},
		{"the kernel gives no controller", "1\n", "memory\n", "cgroup.subtree_control", []string{"runpool/cgroup.procs=1"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			put(t, root+"/cgroup.procs", test.held, 0o644)
			put(t, root+"/cgroup.controllers", test.controllers, 0o644)
			var written []string
			err := delegate(root, func(path, text string) error {
				name := strings.TrimPrefix(path, root+"/")
				if name == test.refused {
					return errors.New("busy")
				}
				written = append(written, name+"="+text)
				return nil
			})
			if whole := test.name == "all is there"; (err == nil) != whole || !slices.Equal(written, test.written) {
				t.Errorf("%q was written, %v", written, err)
			}
		})
	}
}

// users makes the files of an image that has two users, and lines that Docker
// passes over.
func users(t *testing.T) string {
	t.Helper()
	etc := t.TempDir()
	put(t, etc+"/passwd", `# name:password:user:group:comment:home:shell
root:x:0:0:root:/root:/bin/sh

one word
broken:x:1001::no group:/home/broken:/bin/sh
runner:x:1001:1001:the runner:/home/runner:/bin/sh
short:x:1002:1002
4294967295:x:0:0:a name of digits:/root:/bin/sh
`, 0o644)
	put(t, etc+"/group", `root:x:0:
#docker:x:5:runner
one word
sudo:x:27:other,runner
docker:x:123:runner
runner:x:1001:runner
nobody:x:4294967295:runner
runners:x:124:runners
`, 0o644)
	return etc
}

// TestTheUserIsReadAsDockerReadsIt: docker run --user gives each of these.
func TestTheUserIsReadAsDockerReadsIt(t *testing.T) {
	etc := users(t)
	every := []uint32{1001, 27, 123}
	for text, want := range map[string]identity{
		"runner":        {"runner", "/home/runner", 1001, 1001, every},
		"1001":          {"runner", "/home/runner", 1001, 1001, every},
		"runner:docker": {"runner", "/home/runner", 1001, 123, []uint32{123}},
		"1001:4242":     {"runner", "/home/runner", 1001, 4242, []uint32{4242}},
		"short":         {"short", "", 1002, 1002, []uint32{1002}},
		"4242":          {"4242", "/", 4242, 0, []uint32{0}},
		"4242:docker":   {"4242", "/", 4242, 123, []uint32{123}},
		"0":             {"root", "/root", 0, 0, []uint32{0}},
	} {
		t.Run(text, func(t *testing.T) {
			if got, err := lookUp(etc, text); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%+v, %v; want %+v", got, err, want)
			}
		})
	}
	for _, text := range []string{"", "none", "broken", "runner:none", "4294967295", "-1"} {
		if got, err := lookUp(etc, text); err == nil {
			t.Errorf("%q is %+v", text, got)
		}
	}
	if got, err := lookUp(t.TempDir(), "1001"); err != nil || got.user != 1001 {
		t.Errorf("in an image with no file of users, %+v, %v", got, err)
	}
}

// image is a folder with every program that an image needs, another with those
// that Runpool brings, and the order of a capsule that is made from them.
func image(t *testing.T) (root, bin string, o protocol.Order) {
	t.Helper()
	root, bin = t.TempDir(), t.TempDir()
	for _, name := range []string{"dockerd", "containerd", "runc", "docker", "runner", "listener"} {
		put(t, filepath.Join(root, name), "", 0o755)
	}
	for _, name := range []string{"iptables", "ip6tables"} {
		put(t, filepath.Join(bin, name), "", 0o755)
	}
	return root, bin, protocol.Order{
		User: "root", Folder: root, Variables: []string{"PATH=" + root},
		Runner: []string{root + "/runner"}, Listener: root + "/listener",
	}
}

func TestAllThatAnImageLacksIsNamedAtOnce(t *testing.T) {
	root, bin, o := image(t)
	if names := lacking(bin, o, o.Variables); len(names) > 0 {
		t.Errorf("a whole image lacks %q", names)
	}
	o.User, o.Folder, o.Listener = "nobody-has-this-name", root+"/runner", root+"/none"
	o.Runner = []string{root + "/run"}
	o.Variables = []string{"PATH=/nowhere"}
	bin = t.TempDir()
	put(t, bin+"/docker", "", 0o755) // A job does not find it there.
	want := []string{
		"the program dockerd", "the program containerd", "the program runc", "the program iptables", "the program ip6tables",
		"the program docker", "the program " + root + "/run", "the program " + root + "/none",
		"the user nobody-has-this-name", "the folder " + root + "/runner",
	}
	if names := lacking(bin, o, o.Variables); !slices.Equal(names, want) {
		t.Errorf("%q", names)
	}
}

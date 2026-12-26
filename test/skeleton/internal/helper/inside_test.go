// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rhobuild/runpool/v2/test/skeleton/internal/order"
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
		name, held, controllers string
		written                 []string
		given                   bool
	}{
		{"all is there", "1\n17\n", "cpu memory pids\n", []string{"runpool/cgroup.procs=1", "runpool/cgroup.procs=17", "cgroup.subtree_control=+cpu +memory +pids"}, true},
		{"there is no controller", "1\n", "\n", []string{"runpool/cgroup.procs=1"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			put(t, root+"/cgroup.procs", test.held, 0o644)
			put(t, root+"/cgroup.controllers", test.controllers, 0o644)
			var written []string
			err := delegate(root, func(path, text string) error {
				name, err := filepath.Rel(root, path)
				written = append(written, filepath.ToSlash(name)+"="+text)
				return err
			})
			if (err == nil) != test.given || !slices.Equal(written, test.written) {
				t.Errorf("%q was written, %v", written, err)
			}
		})
	}
}

func TestAGroupThatTheKernelRefusesIsAnError(t *testing.T) {
	busy := errors.New("busy")
	for _, refused := range []string{"runpool/cgroup.procs", "cgroup.subtree_control"} {
		root := t.TempDir()
		put(t, root+"/cgroup.procs", "1\n", 0o644)
		put(t, root+"/cgroup.controllers", "memory\n", 0o644)
		err := delegate(root, func(path, _ string) error {
			if path == filepath.Join(root, refused) {
				return busy
			}
			return nil
		})
		if !errors.Is(err, busy) {
			t.Errorf("%s was refused, and the error is %v", refused, err)
		}
	}
}

func TestTheGatewayIsTheOnlyServerOfNames(t *testing.T) {
	path := put(t, t.TempDir()+"/resolv.conf", "nameserver 127.0.0.11\nsearch somewhere.example\noptions edns0\n", 0o644)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Resolve(path, netip.MustParseAddr("10.1.0.2")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "nameserver 10.1.0.2\n" {
		t.Errorf("%q, %v", got, err)
	}
	// Docker mounted this very file: another in its place would not be seen.
	if after, err := os.Stat(path); err != nil || !os.SameFile(before, after) {
		t.Errorf("the file is another one, %v", err)
	}
}

func TestAUserIsANumberThatAnIntHolds(t *testing.T) {
	for text, want := range map[string]uint32{
		"0": 0, "1001": 1001, "2147483647": 1<<31 - 1,
		"2147483648": 0, "4294967295": 0, "-1": 0, "runner": 0, "": 0,
	} {
		got, err := number(text)
		if refused := want == 0 && text != "0"; got != want || (err != nil) != refused {
			t.Errorf("%q gives %d, %v", text, got, err)
		}
	}
}

func TestTheLastValueOfAVariableCounts(t *testing.T) {
	list := []string{"PATH=/first", "PATHS=/other", "PATH=/last=1"}
	if got := variable(list, "PATH"); got != "/last=1" {
		t.Errorf("%q", got)
	}
	if got := variable(list, "HOME"); got != "" {
		t.Errorf("%q", got)
	}
	// Ours is found by Docker before that of the image.
	if got := dockerPath(list); got != order.BinFolder+":/last=1" {
		t.Errorf("Docker looks in %q", got)
	}
}

func TestAProgramIsFoundAsAShellFindsIt(t *testing.T) {
	root := t.TempDir()
	put(t, root+"/first/tool", "", 0o644) // Nobody may run it.
	put(t, root+"/third/tool", "", 0o755)
	if err := os.MkdirAll(root+"/second/tool", 0o755); err != nil {
		t.Fatal(err)
	}
	path := root + "/first:" + root + "/second::relative:" + root + "/third"
	if got, ok := find("tool", path); !ok || got != filepath.Join(root, "third", "tool") {
		t.Errorf("%q, %v", got, ok)
	}
	if got, ok := find("another", path); ok {
		t.Errorf("%q was found", got)
	}
}

func TestAllThatAnImageLacksIsNamedAtOnce(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"dockerd", "containerd", "runc", "iptables", "ip6tables", "runner", "listener"} {
		put(t, filepath.Join(root, name), "", 0o755)
	}
	whole := order.Order{
		User: "root", Folder: root, Variables: []string{"PATH=" + root},
		Runner: []string{root + "/runner"}, Listener: root + "/listener",
	}
	if names := lacking(whole); len(names) > 0 {
		t.Errorf("a whole image lacks %q", names)
	}
	whole.User, whole.Folder, whole.Listener = "nobody-has-this-name", root+"/runner", root+"/none"
	whole.Variables = []string{"PATH=/nowhere"}
	want := []string{
		"the program dockerd", "the program containerd", "the program runc", "the program iptables", "the program ip6tables",
		"the program " + root + "/none", "the user nobody-has-this-name", "the folder " + root + "/runner",
	}
	if names := lacking(whole); !slices.Equal(names, want) {
		t.Errorf("%q", names)
	}
}

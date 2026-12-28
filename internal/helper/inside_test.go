// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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
		name, held, controllers string
		written                 []string
		given                   bool
	}{
		{"all is there", "1\n17\n", "cpu memory pids\n", []string{"runpool/cgroup.procs=1", "runpool/cgroup.procs=17", "cgroup.subtree_control=+cpu +memory +pids"}, true},
		{"there is no controller", "1\n", "\n", []string{"runpool/cgroup.procs=1"}, false},
		{"it is the cgroup of the machine", "0\n0\n1\n", "memory\n", nil, false},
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
	if err := resolve(path, netip.MustParseAddr("10.1.0.2")); err != nil {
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
		"01001":         {"runner", "/home/runner", 1001, 1001, every},
		"+1001":         {"runner", "/home/runner", 1001, 1001, every},
		"1001:":         {"runner", "/home/runner", 1001, 1001, every},
		"1001:123":      {"runner", "/home/runner", 1001, 123, []uint32{123}},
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
	for _, text := range []string{"", ":123", "none", "broken", "runner:none", "4294967295", "runner:4294967295", "-1"} {
		if got, err := lookUp(etc, text); err == nil {
			t.Errorf("%q is %+v", text, got)
		}
	}
	if got, err := lookUp(t.TempDir(), "1001"); err != nil || got.user != 1001 {
		t.Errorf("in an image with no file of users, %+v, %v", got, err)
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
}

func TestDockerFindsTheProgramsOfRunpoolFirst(t *testing.T) {
	if got := dockerPath("/of/runpool", []string{"PATH=/of/the/image"}); got != "/of/runpool:/of/the/image" {
		t.Errorf("it looks in %q", got)
	}
}

// TestAnImageWithNoPathHasDockersOwn: docker run gives it to a container.
func TestAnImageWithNoPathHasDockersOwn(t *testing.T) {
	if got := imagePath([]string{"HOME=/root"}); got != "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin" {
		t.Errorf("it looks in %q", got)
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

// TestAVariableOfTheImageChangesNothing: the image speaks by the order alone.
func TestAVariableOfTheImageChangesNothing(t *testing.T) {
	root, bin, o := image(t)
	o.Variables = []string{"PATH=/nowhere"}
	t.Setenv("PATH", root)
	if names := lacking(bin, o, o.Variables); !slices.Contains(names, "the program dockerd") || !slices.Contains(names, "the program docker") {
		t.Errorf("by its own variable it finds all but %q", names)
	}
	// An image that names no user 0: os/user would take these two for him.
	etc := t.TempDir()
	put(t, etc+"/passwd", "runner:x:1001:1001::/home/runner:/bin/sh\n", 0o644)
	t.Setenv("USER", "runner")
	t.Setenv("HOME", "/of/the/image")
	if got, err := lookUp(etc, "runner"); err != nil || got.user != 1001 || got.home != "/home/runner" {
		t.Errorf("by its own variables the user is %+v, %v", got, err)
	}
}

func TestAProgramIsFoundAsAShellFindsIt(t *testing.T) {
	root := t.TempDir()
	put(t, root+"/first/tool", "", 0o644) // Nobody may run it.
	put(t, root+"/third/tool", "", 0o755)
	if err := os.MkdirAll(root+"/second/tool", 0o755); err != nil {
		t.Fatal(err)
	}
	// Where the helper stands is no place to look.
	t.Chdir(root)
	put(t, root+"/tool", "", 0o755)
	put(t, root+"/relative/tool", "", 0o755)
	path := root + "/first:" + root + "/second::relative:" + root + "/third"
	if got, ok := find("tool", path); !ok || got != filepath.Join(root, "third", "tool") {
		t.Errorf("%q, %v", got, ok)
	}
	if got, ok := find("another", path); ok {
		t.Errorf("%q was found", got)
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

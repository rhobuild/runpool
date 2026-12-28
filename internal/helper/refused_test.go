// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// TestAFileThatCannotBePutIsNamed, and nothing that is in it.
func TestAFileThatCannotBePutIsNamed(t *testing.T) {
	// He is not who runs the test, and so not who has the folders of it.
	runner := identity{name: "runner", home: "/home/runner", user: uint32(os.Getuid()) + 1}
	folder := func(path string) func(*testing.T, *place) {
		return func(t *testing.T, p *place) {
			if err := os.MkdirAll(p.root+path, 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	closed := func(path string, mode fs.FileMode) func(*testing.T, *place) {
		return func(t *testing.T, p *place) {
			folder("/home/runner/.docker")(t, p)
			if err := os.Chmod(p.root+path, mode); err != nil {
				t.Fatal(err)
			}
		}
	}
	long := "/" + strings.Repeat("a", 300)
	link := func(to string) func(*testing.T, *place) {
		return func(t *testing.T, p *place) {
			folder("/out")(t, p)
			if err := os.Symlink(to, p.root+"/opt"); err != nil {
				t.Fatal(err)
			}
		}
	}
	const linked = "the file /opt/a: ROOT/opt is a link to %q, and a file goes only where its own path says: give it the path without links"
	for name, test := range map[string]struct {
		before func(*testing.T, *place)
		files  []string
		want   string
	}{
		"a folder is there":            {folder("/opt/a"), []string{"/opt/a"}, "the file /opt/a: there is a folder in its place"},
		"another is in it":             {nil, []string{"/opt/a/b", "/opt/a"}, "the file /opt/a: there is a folder in its place"},
		"it is in another":             {nil, []string{"/opt/a", "/opt/a/b"}, "the file /opt/a/b: ROOT/opt/a is no folder"},
		"its folder is a link":         {link("out"), []string{"/opt/a"}, fmt.Sprintf(linked, "out")},
		"its folder is a link out":     {link("/"), []string{"/opt/a"}, fmt.Sprintf(linked, "/")},
		"its folder is a link to none": {link("none"), []string{"/opt/a"}, fmt.Sprintf(linked, "none")},
		"a folder above is a link":     {link("out"), []string{"/opt/b/c/a"}, strings.Replace(fmt.Sprintf(linked, "out"), "/opt/a", "/opt/b/c/a", 1)},
		"a folder of his home is closed to him, who may read its names": {
			closed("/home/runner/.docker", 0o744), []string{"/home/runner/.docker/a"},
			"the file /home/runner/.docker/a: ROOT/home/runner/.docker is closed to the user runner, whose home the file is for",
		},
		"a folder above his home is closed to him": {
			closed("/home", 0o700), []string{"/home/runner/a"}, "the file /home/runner/a: ROOT/home is closed to the user runner, whose home the file is for",
		},
		"Linux takes no such name":   {nil, []string{long}, "the file " + long + ": lstat ROOT" + long + ": file name too long"},
		"Linux takes no such folder": {nil, []string{long + "/a"}, "the file " + long + "/a: lstat ROOT" + long + ": file name too long"},
		"its owner is refused": {func(_ *testing.T, p *place) {
			p.chown = func(string, int, int) error { return errors.New("no owner") }
		}, []string{"/a"}, "the file /a: no owner"},
		"the owner of its folder is refused": {func(_ *testing.T, p *place) {
			p.chown = func(path string, _, _ int) error {
				if path == p.root+"/opt" {
					return errors.New("no owner")
				}
				return nil
			}
		}, []string{"/opt/a"}, "the file /opt/a: no owner"},
	} {
		t.Run(name, func(t *testing.T) {
			p, _ := rooted(t)
			var o protocol.Order
			for _, to := range test.files {
				o.Files = append(o.Files, given(t, to, inFile))
			}
			if test.before != nil {
				test.before(t, &p)
			}
			err := p.deliver(t.Context(), o, runner)
			if want := strings.ReplaceAll(test.want, "ROOT", p.root); err == nil || err.Error() != want {
				t.Errorf("it says %v, and not %s", err, want)
			}
			if all, err := os.ReadDir(p.root + "/out"); err != nil && !errors.Is(err, fs.ErrNotExist) || len(all) > 0 {
				t.Errorf("where the link leads there is %v, %v", all, err)
			}
		})
	}
	t.Run("the disk is full", func(t *testing.T) {
		p, _ := rooted(t)
		// More than what the tests themselves write, whose log is a file too.
		const room = 1 << 20
		o := protocol.Order{Files: []protocol.File{given(t, "/a", strings.Repeat(inFile, room/len(inFile)+1))}}
		full(t, room)
		err := p.deliver(t.Context(), o, identity{})
		if !errors.Is(err, syscall.EFBIG) || !strings.HasPrefix(err.Error(), "the file /a: ") || strings.Contains(err.Error(), inFile) {
			t.Errorf("it says %v", err)
		}
	})
	t.Run("it was not copied", func(t *testing.T) {
		p, _ := rooted(t)
		o := protocol.Order{Files: []protocol.File{{From: p.root + "/none", To: "/a"}}}
		if err := p.deliver(t.Context(), o, identity{}); !errors.Is(err, fs.ErrNotExist) || !strings.HasPrefix(err.Error(), "the file /a: ") {
			t.Errorf("it says %v", err)
		}
	})
}

// full gives no more room than this to a file of this process, as a disk with little of it.
func full(t *testing.T, room uint64) {
	t.Helper()
	var was syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &was); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: room, Max: was.Max}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &was); err != nil {
			t.Fatal(err)
		}
	})
}

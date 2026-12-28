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
		"a folder is there":    {folder("/opt/a"), []string{"/opt/a"}, "the file /opt/a: there is a folder in its place"},
		"it is in another":     {nil, []string{"/opt/a", "/opt/a/b"}, "the file /opt/a/b: ROOT/opt/a is no folder"},
		"its folder is a link": {link("out"), []string{"/opt/a"}, fmt.Sprintf(linked, "out")},
		"a folder of his home is closed to him, who may read its names": {
			closed("/home/runner/.docker", 0o744), []string{"/home/runner/.docker/a"},
			"the file /home/runner/.docker/a: ROOT/home/runner/.docker is closed to the user runner, whose home the file is for",
		},
		"a folder above his home is closed to him": {
			closed("/home", 0o700), []string{"/home/runner/a"}, "the file /home/runner/a: ROOT/home is closed to the user runner, whose home the file is for",
		},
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
	t.Run("its copy breaks", func(t *testing.T) { // as on a disk that is full
		p, _ := rooted(t)
		o := protocol.Order{Files: []protocol.File{{From: p.root, To: "/a"}}} // A folder opens, and cannot be read.
		if err := p.deliver(t.Context(), o, identity{}); !errors.Is(err, syscall.EISDIR) || !strings.HasPrefix(err.Error(), "the file /a: ") {
			t.Errorf("it says %v", err)
		}
	})
}

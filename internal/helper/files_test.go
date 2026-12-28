// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package helper

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// inFile is in each file that these tests deliver, and in nothing that is told.
const inFile = "a-mark-of-the-file"

// rooted is a place whose root is a folder of the test. owners has whom each path was
// given to, since the kernel lets root alone do it.
func rooted(t *testing.T) (p place, owners map[string]string) {
	t.Helper()
	owners = map[string]string{}
	var err error
	if p.root, err = filepath.EvalSymlinks(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	p.chown = func(path string, user, group int) error {
		owners[strings.TrimPrefix(path, p.root)] = fmt.Sprintf("%d:%d", user, group)
		return nil
	}
	return p, owners
}

// given is a file that was copied into the capsule, and goes to a place.
func given(t *testing.T, to, content string) protocol.File {
	t.Helper()
	return protocol.File{From: put(t, filepath.Join(t.TempDir(), "0"), content, 0o600), To: to}
}

// folders gives the mode of each folder of an image.
func folders(t *testing.T, root string) map[string]fs.FileMode {
	t.Helper()
	all := map[string]fs.FileMode{}
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return err
		}
		info, err := os.Lstat(path)
		all[path] = info.Mode()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return all
}

// TestAFileIsOfWhomItIsFor: the user's in his home, with the folders that are made there,
// and nobody else reads it. Any other is root's, and is closed to nobody. A folder of the
// image stays as it is.
func TestAFileIsOfWhomItIsFor(t *testing.T) {
	type image []func(root string) error
	folder := func(path string, mode fs.FileMode) func(root string) error {
		return func(root string) error { return errors.Join(os.MkdirAll(root+path, 0o755), os.Chmod(root+path, mode)) }
	}
	link := func(at, to string) func(root string) error {
		return func(root string) error { return os.Symlink(strings.ReplaceAll(to, "ROOT", root), root+at) }
	}
	for name, test := range map[string]struct {
		home      string // of the user, by the image
		variables []string
		overrides string
		image     image
		files     []string
		execute   bool
		want      map[string]string
	}{
		"in his home": {
			home: "/home/runner", image: image{folder("/home/runner", 0o755)}, files: []string{"/home/runner/.m2/settings.xml", "/home/runner/.npmrc"},
			want: map[string]string{
				"/home/runner/.m2": "drwxr-xr-x 1001:123", "/home/runner/.m2/settings.xml": "-rw------- 1001:123", "/home/runner/.npmrc": "-rw------- 1001:123",
			},
		},
		"in a home that is not there": {
			home: "/home/app", files: []string{"/home/app/a/b/c", "/home/app/a/d"}, want: map[string]string{
				"/home": "drwxr-xr-x 0:0", "/home/app": "drwxr-xr-x 1001:123", "/home/app/a": "drwxr-xr-x 1001:123", "/home/app/a/b": "drwxr-xr-x 1001:123",
				"/home/app/a/b/c": "-rw------- 1001:123", "/home/app/a/d": "-rw------- 1001:123",
			},
		},
		"beside his home": {
			home: "/home/app", image: image{folder("/home/app", 0o755)}, files: []string{"/home/apple/a"},
			want: map[string]string{"/home/apple": "drwxr-xr-x 0:0", "/home/apple/a": "-rw-r--r-- 0:0"},
		},
		"in the system": {
			home: "/home/app", image: image{folder("/etc/apt", 0o755)}, files: []string{"/etc/apt/apt.conf.d/90proxy", "/a"},
			want: map[string]string{"/etc/apt/apt.conf.d": "drwxr-xr-x 0:0", "/etc/apt/apt.conf.d/90proxy": "-rw-r--r-- 0:0", "/a": "-rw-r--r-- 0:0"},
		},
		"a program in his home":   {home: "/home", image: image{folder("/home", 0o755)}, files: []string{"/home/a.sh"}, execute: true, want: map[string]string{"/home/a.sh": "-rwx------ 1001:123"}},
		"a program of the system": {home: "/home", image: image{folder("/opt", 0o755)}, files: []string{"/opt/a.sh"}, execute: true, want: map[string]string{"/opt/a.sh": "-rwxr-xr-x 0:0"}},
		"in the home that the image names in a variable": {
			home: "/home", variables: []string{"HOME=/data"}, files: []string{"/data/a", "/home/a"},
			want: map[string]string{"/data": "drwxr-xr-x 1001:123", "/data/a": "-rw------- 1001:123", "/home": "drwxr-xr-x 0:0", "/home/a": "-rw-r--r-- 0:0"},
		},
		"in the home that the profile names": {
			home: "/home", variables: []string{"HOME=/data"}, overrides: "HOME=/srv", files: []string{"/data/a", "/srv/a"},
			want: map[string]string{"/data": "drwxr-xr-x 0:0", "/data/a": "-rw-r--r-- 0:0", "/srv": "drwxr-xr-x 1001:123", "/srv/a": "-rw------- 1001:123"},
		},
		"with no home but the root": {home: "/", files: []string{"/opt/a"}, want: map[string]string{"/opt": "drwxr-xr-x 0:0", "/opt/a": "-rw-r--r-- 0:0"}},
		"with no home":              {files: []string{"/opt/a"}, want: map[string]string{"/opt": "drwxr-xr-x 0:0", "/opt/a": "-rw-r--r-- 0:0"}},
		"in a home that a link of the image leads to": {
			home: "/home/runner", image: image{folder("/var/home/runner", 0o755), link("/home", "var/home")},
			files: []string{"/var/home/runner/a"}, want: map[string]string{"/var/home/runner/a": "-rw------- 1001:123"},
		},
		"in a home that is a link itself": {
			home: "/home/runner", image: image{folder("/data/runner", 0o755), folder("/home", 0o755), link("/home/runner", "../data/runner")},
			files: []string{"/data/runner/a"}, want: map[string]string{"/data/runner/a": "-rw------- 1001:123"},
		},
		"in a home that is not there, behind a link": {
			home: "/home/app", image: image{folder("/var/home", 0o755), link("/home", "var/home")}, files: []string{"/var/home/app/.m2/settings.xml", "/var/home/a"},
			want: map[string]string{
				"/var/home/app": "drwxr-xr-x 1001:123", "/var/home/app/.m2": "drwxr-xr-x 1001:123", "/var/home/app/.m2/settings.xml": "-rw------- 1001:123",
				"/var/home/a": "-rw-r--r-- 0:0",
			},
		},
		"in a home that is a link to nothing": {
			home: "/app", image: image{link("/app", "ROOT/data/app")}, files: []string{"/data/app/a"},
			want: map[string]string{"/data": "drwxr-xr-x 0:0", "/data/app": "drwxr-xr-x 1001:123", "/data/app/a": "-rw------- 1001:123"},
		},
		"beside a home that is a link to itself": {
			home: "/home/app", image: image{folder("/home", 0o755), link("/home/app", "app")}, files: []string{"/home/a"},
			want: map[string]string{"/home/a": "-rw-r--r-- 0:0"},
		},
		"in folders with rights of their own": {
			home: "/home/app", image: image{folder("/tmp", 0o777|fs.ModeSticky), folder("/root", 0o700)},
			files: []string{"/tmp/a", "/root/a"}, want: map[string]string{"/tmp/a": "-rw-r--r-- 0:0", "/root/a": "-rw-r--r-- 0:0"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			p, owners := rooted(t)
			for _, step := range test.image {
				if err := step(p.root); err != nil {
					t.Fatal(err)
				}
			}
			o := protocol.Order{Variables: test.variables}
			if test.overrides != "" {
				o.Overrides = []secret.Text{secret.Hide(test.overrides)}
			}
			for _, to := range test.files {
				one := given(t, to, inFile+to)
				one.Execute = test.execute
				o.Files = append(o.Files, one)
			}
			before := folders(t, p.root)
			kept := syscall.Umask(0o077) // What the process keeps back changes nothing.
			err := p.deliver(t.Context(), o, identity{home: test.home, user: 1001, group: 123, groups: []uint32{123}})
			syscall.Umask(kept)
			if err != nil {
				t.Fatal(err)
			}
			after := folders(t, p.root)
			for path, mode := range before {
				if after[path] != mode {
					t.Errorf("%s of the image was %v, and is %v", path, mode, after[path])
				}
			}
			got := map[string]string{}
			for path, owner := range owners {
				info, err := os.Lstat(p.root + path)
				if err != nil {
					t.Fatal(err)
				}
				got[path] = info.Mode().String() + " " + owner
			}
			if !maps.Equal(got, test.want) {
				t.Errorf("it made\n%v\nwant\n%v", got, test.want)
			}
			for _, to := range test.files {
				if text, err := os.ReadFile(p.root + to); err != nil || string(text) != inFile+to {
					t.Errorf("%s has %q, %v", to, text, err)
				}
			}
		})
	}
}

// TestAFileTakesThePlaceOfWhatIsThere, whole, and changes nothing that has another path.
func TestAFileTakesThePlaceOfWhatIsThere(t *testing.T) {
	const kept = "what the image has, which is longer than the file"
	for name, before := range map[string]func(place, other string) error{
		"nothing":                func(string, string) error { return nil },
		"a file that none reads": func(place, _ string) error { return os.WriteFile(place, []byte(kept), 0) },
		"a file with two names":  func(place, other string) error { return os.Link(other, place) },
		"a link to a file":       func(place, other string) error { return os.Symlink(other, place) },
		"a link to a folder":     func(place, other string) error { return os.Symlink(filepath.Dir(other), place) },
		"a link to nothing":      func(place, _ string) error { return os.Symlink("none", place) },
		"a pipe":                 func(place, _ string) error { return syscall.Mkfifo(place, 0o600) },
	} {
		for _, content := range []string{"", "a\x00\xff\r\n" + inFile} {
			t.Run(fmt.Sprintf("%s, and %d bytes", name, len(content)), func(t *testing.T) {
				p, _ := rooted(t)
				other := put(t, p.root+"/other/file", kept, 0o640)
				place := p.root + "/file"
				if err := before(place, other); err != nil {
					t.Fatal(err)
				}
				o := protocol.Order{Files: []protocol.File{given(t, "/file", content)}}
				if err := within(t, func() error { return p.deliver(t.Context(), o, identity{}) }); err != nil {
					t.Fatal(err)
				}
				info, err := os.Lstat(place)
				if err != nil || info.Mode() != 0o644 {
					t.Fatalf("it is %v, %v", info, err)
				}
				if text, err := os.ReadFile(place); err != nil || string(text) != content {
					t.Errorf("it has %q, %v", text, err)
				}
				if text, err := os.ReadFile(other); err != nil || string(text) != kept {
					t.Errorf("another file has %q, %v", text, err)
				}
				if info, err := os.Stat(other); err != nil || info.Mode() != 0o640 {
					t.Errorf("another file is %v, %v", info, err)
				}
				if all, err := os.ReadDir(p.root + "/other"); err != nil || len(all) != 1 {
					t.Errorf("another folder has %v, %v", all, err)
				}
			})
		}
	}
}

// TestACapsulePutsAFileWhereItsPathSays, from the root of its file system on, and gives it
// away by the kernel: here to who runs the test, in a home that is closed to all others.
func TestACapsulePutsAFileWhereItsPathSays(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err == nil {
		err = os.Chmod(home, 0o700)
	}
	if err != nil {
		t.Fatal(err)
	}
	o := protocol.Order{Files: []protocol.File{given(t, home+"/a", inFile)}}
	if err := inside().deliver(t.Context(), o, identity{home: home, user: uint32(os.Getuid()), group: uint32(os.Getgid())}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(home + "/a")
	if err != nil || info.Mode() != 0o600 {
		t.Fatalf("it is %v, %v", info, err)
	}
	if text, err := os.ReadFile(home + "/a"); err != nil || string(text) != inFile {
		t.Errorf("it has %q, %v", text, err)
	}
}

// TestAStopEndsTheDelivery between two files.
func TestAStopEndsTheDelivery(t *testing.T) {
	p, owners := rooted(t)
	ctx, stop := context.WithCancelCause(t.Context())
	noted := p.chown
	p.chown = func(path string, user, group int) error {
		stop(errors.New("stopped"))
		return noted(path, user, group)
	}
	o := protocol.Order{Files: []protocol.File{given(t, "/a", inFile), given(t, "/b", inFile)}}
	if err := p.deliver(ctx, o, identity{}); err == nil || err.Error() != "the files of the profile: stopped" {
		t.Errorf("it says %v", err)
	}
	if want := map[string]string{"/a": "0:0"}; !maps.Equal(owners, want) {
		t.Errorf("it put %v, and not %v", owners, want)
	}
}

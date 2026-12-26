// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package image

import (
	"archive/tar"
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/tools/build/iptables"
	"github.com/rhobuild/runpool/v2/tools/oci"
)

// TestAnImageThatStartsInAnotherWayIsRefused: with the user of the base the controller
// reads no credential and opens no socket.
func TestAnImageThatStartsInAnotherWayIsRefused(t *testing.T) {
	right := func() *oci.Image {
		return &oci.Image{User: "0", Entrypoint: []string{"/runpool"}, Command: []string{"serve"}, Labels: map[string]string{"a": "b"}}
	}
	labels := words{"a": "b"}
	if wrong := settings(right(), labels); wrong != nil {
		t.Errorf("a right one is refused: %v", wrong)
	}
	for name, change := range map[string]func(*oci.Image){
		"the user of the base": func(one *oci.Image) { one.User = "65532" },
		"no user":              func(one *oci.Image) { one.User = "" },
		"another program":      func(one *oci.Image) { one.Entrypoint = []string{"/runpool-helper"} },
		"another command":      func(one *oci.Image) { one.Command = nil },
		"a label that is gone": func(one *oci.Image) { one.Labels = nil },
		"a label too many":     func(one *oci.Image) { one.Labels["c"] = "d" },
	} {
		one := right()
		change(one)
		if wrong := settings(one, labels); len(wrong) != 1 {
			t.Errorf("%s: %v", name, wrong)
		}
	}
}

func TestEachFileOfTheImageIsOneThatIsKnown(t *testing.T) {
	want := map[string]oci.File{
		"/runpool": {Path: "/runpool", SHA256: "aa", Mode: 0o755, Size: 2},
		"/name":    {Path: "/name", Link: "runpool", Mode: fs.ModeSymlink | 0o777},
	}
	if wrong := differences(maps.Clone(want), want); wrong != nil {
		t.Errorf("the same files are refused: %v", wrong)
	}
	for told, change := range map[string]func(map[string]oci.File){
		"/runpool is missing": func(got map[string]oci.File) { delete(got, "/runpool") },
		"/runpool is {Path:/runpool SHA256:bb": func(got map[string]oci.File) {
			got["/runpool"] = oci.File{Path: "/runpool", SHA256: "bb", Mode: 0o755, Size: 2}
		},
		"/name is {Path:/name SHA256: Link:sh": func(got map[string]oci.File) {
			got["/name"] = oci.File{Path: "/name", Link: "sh", Mode: fs.ModeSymlink | 0o777}
		},
		"/bin/sh is neither of the base nor of our": func(got map[string]oci.File) { got["/bin/sh"] = oci.File{Path: "/bin/sh"} },
	} {
		got := maps.Clone(want)
		change(got)
		if wrong := errors.Join(differences(got, want)...); wrong == nil || !strings.HasPrefix(wrong.Error(), told) {
			t.Errorf("%q is told as %v", told, wrong)
		}
	}
}

// TestOurFilesHaveTheirRightsInTheImage: whatever a machine gives to a new file, a
// program may be run by all and written by root alone, and a text is not to be run.
func TestOurFilesHaveTheirRightsInTheImage(t *testing.T) {
	folder := t.TempDir()
	for name, content := range map[string]string{
		"runpool": "one", "runpool-helper": "two", "licences/go/LICENSE": "three",
		"runpool-tools/" + iptables.Program: "four", "capsule-supervisor": "of version 1",
	} {
		name = filepath.Join(folder, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(name), 0o700), os.WriteFile(name, []byte(content), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(iptables.Program, filepath.Join(folder, "runpool-tools", "iptables")); err != nil {
		t.Fatal(err)
	}
	got := map[string]oci.File{"/etc": {Path: "/etc", Mode: fs.ModeDir | 0o755}}
	of := time.Date(2027, 1, 4, 12, 0, 0, 0, time.UTC)
	if err := own(folder, of, got); err != nil {
		t.Fatal(err)
	}
	const program, text, dir = 0o755, 0o644, fs.ModeDir | 0o755
	want := map[string]fs.FileMode{
		"/etc": dir, "/runpool": program, "/runpool-helper": program, "/licences": dir, "/licences/go": dir, "/licences/go/LICENSE": text,
		"/runpool-tools": dir, "/runpool-tools/" + iptables.Program: program, "/runpool-tools/iptables": fs.ModeSymlink | 0o777,
	}
	modes := map[string]fs.FileMode{}
	for name, file := range got {
		modes[name] = file.Mode
	}
	if !maps.Equal(modes, want) {
		t.Errorf("the files are %v, and not %v", modes, want)
	}
	if one := got["/licences/go/LICENSE"]; one.Size != 5 || one.Time != of.Unix() || one.SHA256 != "8b5b9db0c13db24256c829aa364aa90c6d2eba318b9232a4ab9313b954d3555f" {
		t.Errorf("a text is %+v", one)
	}
	if one := got["/runpool-tools/iptables"]; one.Link != iptables.Program {
		t.Errorf("a name of the program is %+v", one)
	}
}

// TestAnImageWithoutTheNoticeOfAPartIsRefused: the terms of each one ask that its text
// goes with the program.
func TestAnImageWithoutTheNoticeOfAPartIsRefused(t *testing.T) {
	whole := map[string]oci.File{}
	for _, name := range []string{
		"/licences/runpool/LICENSE", "/licences/runpool/NOTICE", "/licences/go/LICENSE",
		"/licences/modernc.org/libc@v1.2.3/LICENSE-3RD-PARTY.md", "/runpool-tools/NOTICE",
		"/runpool-tools/licences/iptables", "/runpool-tools/licences/libnftnl", "/runpool-tools/licences/libmnl",
		"/runpool-tools/licences/musl", "/runpool-tools/licences/gcc/copyright", "/runpool-tools/licences/gcc/GPL-3",
	} {
		whole[name] = oci.File{Path: name, Mode: 0o644, Size: 1}
	}
	if wrong := silences(whole); wrong != nil {
		t.Errorf("an image with all of them is refused: %v", wrong)
	}
	for name, file := range whole {
		without := maps.Clone(whole)
		delete(without, name)
		empty := maps.Clone(whole)
		file.Size = 0
		empty[name] = file
		if len(silences(without)) != 1 || len(silences(empty)) != 1 {
			t.Errorf("without %s, or with nothing in it, the image is taken", name)
		}
	}
}

// drawn are the files of one architecture, with every one that an image has to have.
func drawn(t *testing.T, root, architecture string) {
	t.Helper()
	files := map[string]string{
		"runpool": "one", "runpool-helper": "two", "runpool-tools/NOTICE": iptables.Notice(), "runpool-tools/" + iptables.Program: "three",
		"runpool-tools/licences/gcc/copyright": "text", "runpool-tools/licences/gcc/GPL-3": "text",
		"licences/runpool/LICENSE": "text", "licences/runpool/NOTICE": "text", "licences/go/LICENSE": "text",
		"licences/modernc.org/libc@v1.2.3/LICENSE-3RD-PARTY.md": "text",
	}
	for _, source := range iptables.Sources() {
		files["runpool-tools/licences/"+source.Name] = "text"
	}
	for name, content := range files {
		name = filepath.Join(Folder(root, architecture), filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(name), 0o755), os.WriteFile(name, []byte(content), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range iptables.Names() {
		if err := os.Symlink(iptables.Program, filepath.Join(Folder(root, architecture), "runpool-tools", name)); err != nil {
			t.Fatal(err)
		}
	}
}

// layer packs the files of one architecture as BuildKit does, but for what a change does.
func layer(t *testing.T, root, architecture string, of time.Time, change func(*tar.Header)) []byte {
	t.Helper()
	files := map[string]oci.File{}
	if err := own(Folder(root, architecture), of, files); err != nil {
		t.Fatal(err)
	}
	var packed bytes.Buffer
	to := tar.NewWriter(&packed)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		file := files[name]
		header := &tar.Header{Typeflag: tar.TypeReg, Name: name, Linkname: file.Link, Size: file.Size, Mode: int64(file.Mode.Perm()), ModTime: of}
		var content []byte
		switch {
		case file.Mode.IsDir():
			header.Typeflag = tar.TypeDir
		case file.Mode.Type() == fs.ModeSymlink:
			header.Typeflag = tar.TypeSymlink
		default:
			var err error
			if content, err = os.ReadFile(filepath.Join(Folder(root, architecture), filepath.FromSlash(name))); err != nil {
				t.Fatal(err)
			}
		}
		change(header)
		if err := to.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := to.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := to.Close(); err != nil {
		t.Fatal(err)
	}
	return packed.Bytes()
}

// TestAWrongImageIsRefused draws the whole image, right and then wrong in one thing. The
// iptables is never the one of the recipe, which no test can draw, so that is always told.
func TestAWrongImageIsRefused(t *testing.T) {
	const always = "/runpool-tools/" + iptables.Program + " is not the one that its recipe gives"
	of, says := time.Date(2027, 1, 4, 12, 0, 0, 0, time.UTC), words{"a": "b"}
	at := func(name string, change func(*tar.Header)) func(*tar.Header) {
		return func(header *tar.Header) {
			if header.Name == name {
				change(header)
			}
		}
	}
	for name, test := range map[string]struct {
		folder func(string) error // changes the files of one architecture before the image is made
		header func(*tar.Header)
		image  func(*oci.Image)
		index  func(map[string]oci.Drawn, map[string]string)
		told   string
	}{
		"a right one":    {},
		"another user":   {image: func(one *oci.Image) { one.User = "65532" }, told: "its user is"},
		"a variable":     {image: func(one *oci.Image) { one.Rest.Env = []string{"A=b"} }, told: "the rest of its settings"},
		"another folder": {image: func(one *oci.Image) { one.Rest.WorkingDir = "/tmp" }, told: "the rest of its settings"},
		"another owner":  {header: at("/runpool", func(header *tar.Header) { header.Uid = 65532 }), told: "/runpool is"},
		"rights of a file": {header: at("/runpool-helper", func(header *tar.Header) {
			header.PAXRecords = map[string]string{"SCHILY.xattr.security.capability": "all"}
		}), told: "/runpool-helper is"},
		"an older hour":  {header: at("/licences", func(header *tar.Header) { header.ModTime = of.Add(-time.Hour) }), told: "/licences is"},
		"a lost licence": {folder: func(folder string) error { return os.Remove(filepath.Join(folder, "licences", "go", "LICENSE")) }, told: "the notice /licences/go/LICENSE"},
		"a lost name": {folder: func(folder string) error {
			return os.Remove(filepath.Join(folder, "runpool-tools", "ip6tables-restore"))
		}, told: "/runpool-tools/ip6tables-restore is no name"},
		"an older notice": {folder: func(folder string) error {
			return os.WriteFile(filepath.Join(folder, "runpool-tools", "NOTICE"), []byte("old"), 0o600)
		}, told: "/runpool-tools/NOTICE is not the one"},
		"a file of the machine": {folder: func(folder string) error {
			return os.WriteFile(filepath.Join(folder, "runpool-tools", ".DS_Store"), nil, 0o600)
		}, told: "/runpool-tools/.DS_Store is nothing"},
		"a third architecture": {index: func(all map[string]oci.Drawn, _ map[string]string) { all["riscv64"] = all["arm64"] }, told: "its index names 3 images"},
		"an annotation":        {index: func(_ map[string]oci.Drawn, says map[string]string) { says["c"] = "d" }, told: "its index has the annotations"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			bare, whole, words := map[string]oci.Drawn{}, map[string]oci.Drawn{}, maps.Clone(says)
			below := map[string][]byte{"/etc/passwd": []byte("root")}
			for _, architecture := range Architectures() {
				drawn(t, root, architecture)
				if test.folder != nil {
					if err := test.folder(Folder(root, architecture)); err != nil {
						t.Fatal(err)
					}
				}
				one := oci.Image{User: "0", Entrypoint: []string{"/runpool"}, Command: []string{"serve"}, Labels: maps.Clone(says)}
				if test.image != nil {
					test.image(&one)
				}
				change := test.header
				if change == nil {
					change = func(*tar.Header) {}
				}
				bare[architecture] = oci.Drawn{Layers: []map[string][]byte{below}}
				whole[architecture] = oci.Drawn{Image: one, Layers: []map[string][]byte{below}, Packed: [][]byte{layer(t, root, architecture, of, change)}}
			}
			if test.index != nil {
				test.index(whole, words)
			}
			base, err := oci.Scratch(t.TempDir(), bare, nil)
			if err != nil {
				t.Fatal(err)
			}
			made, err := oci.Scratch(t.TempDir(), whole, words)
			if err != nil {
				t.Fatal(err)
			}
			err = judge(made, base, root, says, of)
			if err == nil || strings.Count(err.Error(), always) != len(Architectures()) {
				t.Fatalf("it said %v", err)
			}
			other := strings.ReplaceAll(err.Error(), always, "")
			for _, architecture := range Architectures() {
				other = strings.ReplaceAll(other, architecture+": ", "")
			}
			if other = strings.TrimSpace(other); !strings.HasPrefix(other, test.told) || (other == "") != (test.told == "") {
				t.Errorf("it said %q, and not %q", other, test.told)
			}
		})
	}
}

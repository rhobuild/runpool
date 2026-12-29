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
		"a right one":     {},
		"another user":    {image: func(one *oci.Image) { one.User = "65532" }, told: "its user is"},
		"another command": {image: func(one *oci.Image) { one.Command = nil }, told: "it starts "},
		"a lost label":    {image: func(one *oci.Image) { one.Labels = nil }, told: "it has the labels"},
		"a variable":      {image: func(one *oci.Image) { one.Rest.Env = []string{"A=b"} }, told: "the rest of its settings"},
		"another owner":   {header: at("/runpool", func(header *tar.Header) { header.Uid = 65532 }), told: "/runpool is {"},
		"a lost program":  {header: at("/runpool", func(header *tar.Header) { header.Name = "/another" }), told: "/runpool is missing"},
		"one more file": {index: func(all map[string]oci.Drawn, _ map[string]string) {
			one := all["arm64"]
			one.Layers = append(one.Layers, map[string][]byte{"/bin/sh": nil})
			all["arm64"] = one
		}, told: "/bin/sh is neither"},
		"rights of a file": {header: at("/runpool-helper", func(header *tar.Header) {
			header.PAXRecords = map[string]string{"SCHILY.xattr.security.capability": "all"}
		}), told: "/runpool-helper is"},
		"an older hour": {header: at("/licences", func(header *tar.Header) { header.ModTime = of.Add(-time.Hour) }), told: "/licences is"},
		"an empty licence": {folder: func(folder string) error {
			return os.WriteFile(filepath.Join(folder, "licences", "go", "LICENSE"), nil, 0o600)
		}, told: "the notice /licences/go/LICENSE"},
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
			err = judge(made, base, root, Architectures(), says, of)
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

// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package oci

import (
	"archive/tar"
	"bytes"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"
)

// over draws an image of these layers, the lowest first, and gives its files by
// their paths.
func over(t *testing.T, layers ...[]byte) (map[string]File, error) {
	t.Helper()
	l, err := Scratch(t.TempDir(), map[string]Drawn{"arm64": {Packed: layers}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	image, err := l.Image("arm64")
	if err != nil {
		t.Fatal(err)
	}
	files, err := image.Files()
	all := map[string]File{}
	for _, one := range files {
		all[one.Path] = one
	}
	return all, err
}

// layer makes a tar of headers. The content of a regular file is its own name.
func layer(t *testing.T, headers ...tar.Header) []byte {
	t.Helper()
	var all bytes.Buffer
	to := tar.NewWriter(&all)
	for _, header := range headers {
		var content []byte
		if header.Typeflag == tar.TypeReg {
			content = []byte(header.Name)
		}
		header.Size = int64(len(content))
		if err := to.WriteHeader(&header); err != nil {
			t.Fatal(err)
		}
		if _, err := to.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := to.Close(); err != nil {
		t.Fatal(err)
	}
	return all.Bytes()
}

func file(name string) tar.Header { return tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o644} }
func folder(name string) tar.Header {
	return tar.Header{Typeflag: tar.TypeDir, Name: name, Mode: 0o755}
}
func link(name, to string) tar.Header {
	return tar.Header{Typeflag: tar.TypeSymlink, Name: name, Linkname: to, Mode: 0o777}
}
func name(of, to string) tar.Header {
	return tar.Header{Typeflag: tar.TypeLink, Name: of, Linkname: to}
}

func TestALayerHidesWhatIsBelow(t *testing.T) {
	below := layer(t, folder("a"), file("a/one"), file("a/two"), folder("a/b"), file("a/b/three"), file("ab"))
	for _, test := range []struct {
		name  string
		above []tar.Header
		want  string
	}{
		{"a file", []tar.Header{file("a/.wh.one")}, "/a /a/b /a/b/three /a/two /ab"},
		{"a folder with all that is in it", []tar.Header{file(".wh.a")}, "/ab"},
		{"what is in a folder, and not what the same layer has there", []tar.Header{file("a/new"), file("a/.wh..wh..opq")}, "/a /a/new /ab"},
		{"a folder, by a link in its place", []tar.Header{link("a", "ab")}, "/a /ab"},
		{"nothing, by the same folder", []tar.Header{folder("a/")}, "/a /a/b /a/b/three /a/one /a/two /ab"},
	} {
		files, err := over(t, below, layer(t, test.above...))
		if got := strings.Join(slices.Sorted(maps.Keys(files)), " "); err != nil || got != test.want {
			t.Errorf("%s: the image has %s, %v\nand has to have %s", test.name, got, err, test.want)
		}
	}
}

// TestAPathIsToldAsWhatItIs: what the image is judged by is all that an engine takes
// from a layer.
func TestAPathIsToldAsWhatItIs(t *testing.T) {
	program := file("./tools/program")
	program.ModTime, program.Uid, program.Gid = time.Unix(1798300080, 0), 12, 34
	program.PAXRecords = map[string]string{"SCHILY.xattr.user.b": "2", "SCHILY.xattr.user.a": "1"}
	files, err := over(t,
		layer(t, folder("./"), folder("./tools/"), file("./tools/program")),
		layer(t, program, name("/tools/again", "tools/program"), link("tools/name", "program")))
	if err != nil {
		t.Fatal(err)
	}
	is := File{Path: "/tools/program", SHA256: digest.FromString("./tools/program").Encoded(), Mode: 0o644, Size: 15,
		Time: 1798300080, Owner: "12:34", More: `user.a="1" user.b="2"`}
	again := is
	again.Path = "/tools/again"
	want := map[string]File{
		"/tools": {Path: "/tools", Mode: fs.ModeDir | 0o755, Owner: "0:0"}, "/tools/program": is, "/tools/again": again,
		"/tools/name": {Path: "/tools/name", Link: "program", Mode: fs.ModeSymlink | 0o777, Owner: "0:0"},
	}
	if !maps.Equal(files, want) {
		t.Errorf("the image has %+v\nand has to have %+v", files, want)
	}
}

// TestALayerWithNoOneMeaningIsRefused: each one is what the specification forbids, or
// what engines do in two ways. To tell one of them would be a guess.
func TestALayerWithNoOneMeaningIsRefused(t *testing.T) {
	below := layer(t, folder("a"), file("a/one"), file("b"), link("c", "a"))
	for _, test := range []struct {
		name  string
		above []tar.Header
		says  string
	}{
		{"a path out of the root", []tar.Header{file("a/../../outside")}, "leaves the root"},
		{"a name of a file out of the root", []tar.Header{name("inside", "../outside")}, "leaves the root"},
		{"a path twice", []tar.Header{file("a/new"), file("a/new")}, "twice"},
		{"a file in a link below", []tar.Header{file("c/one")}, "/c, which is no folder"},
		{"a removal in a link below", []tar.Header{file("c/.wh.one")}, "/c, which is no folder"},
		{"the removal of no name", []tar.Header{file("a/.wh.")}, "removes no file"},
		{"a folder that it removes too", []tar.Header{file(".wh.a"), folder("a")}, "at once"},
		{"a name of a file below", []tar.Header{name("d", "b")}, "no file that the layer has"},
		{"a kind of no engine", []tar.Header{{Typeflag: 'Z', Name: "d"}}, "no engine"},
	} {
		if files, err := over(t, below, layer(t, test.above...)); err == nil || !strings.Contains(err.Error(), test.says) {
			t.Errorf("%s: the image has %v, and the error %v has to say %q", test.name, files, err, test.says)
		}
	}
}

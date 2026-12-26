// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package oci

import (
	"archive/tar"
	"bytes"
	"io/fs"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"
)

// over draws an image of these layers, the lowest first, and gives its files by
// their paths.
func over(t testing.TB, layers ...[]byte) (map[string]File, error) {
	t.Helper()
	l, err := draw(t.TempDir(), map[string]Drawn{"arm64": {}}, map[string][][]byte{"arm64": layers}, nil)
	if err != nil {
		t.Fatal(err)
	}
	image, err := l.Image("arm64")
	if err != nil {
		t.Fatal(err)
	}
	files, err := image.Files()
	if err != nil {
		return nil, err
	}
	all := map[string]File{}
	for n, one := range files {
		if n > 0 && files[n-1].Path >= one.Path {
			t.Errorf("%s comes after %s", one.Path, files[n-1].Path)
		}
		all[one.Path] = one
	}
	return all, nil
}

// layer makes a tar of headers. The content of a regular file is its own name.
func layer(t testing.TB, headers ...tar.Header) []byte {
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

func paths(files map[string]File) string {
	var all []string
	for name := range files {
		all = append(all, name)
	}
	slices.Sort(all)
	return strings.Join(all, " ")
}

func TestTheLastLayerWins(t *testing.T) {
	below, above := []byte("below"), []byte("above")
	for _, test := range []struct {
		name   string
		layers []map[string][]byte
		want   []byte
	}{
		{"above", []map[string][]byte{{"/program": below}, {"/program": above}}, above},
		{"below", []map[string][]byte{{"/program": above}, {"/program": below}, {"/other": above}}, below},
	} {
		t.Run(test.name, func(t *testing.T) {
			l, err := Scratch(t.TempDir(), map[string]Drawn{"amd64": {Layers: test.layers}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			image, err := l.Image("amd64")
			if err != nil {
				t.Fatal(err)
			}
			files, err := image.Files()
			if err != nil {
				t.Fatal(err)
			}
			program := files[len(files)-1]
			if program.Path != "/program" || program.SHA256 != digest.FromBytes(test.want).Encoded() || program.Size != int64(len(test.want)) {
				t.Errorf("the program is %+v, and has to be %q", program, test.want)
			}
		})
	}
}

func TestALayerHidesWhatIsBelow(t *testing.T) {
	below := layer(t, folder("a"), file("a/one"), file("a/two"), folder("a/b"), file("a/b/three"), file("ab"))
	for _, test := range []struct {
		name  string
		above []tar.Header
		want  string
	}{
		{"nothing", nil, "/a /a/b /a/b/three /a/one /a/two /ab"},
		{"a file", []tar.Header{file("a/.wh.one")}, "/a /a/b /a/b/three /a/two /ab"},
		{"a folder with all that is in it", []tar.Header{file(".wh.a")}, "/ab"},
		{"what is in a folder, and not what the same layer has there", []tar.Header{file("a/new"), file("a/.wh..wh..opq")}, "/a /a/new /ab"},
		{"all", []tar.Header{file(".wh..wh..opq"), file("new")}, "/new"},
		{"a file, which the same layer has too", []tar.Header{file("a/one"), file("a/.wh.one")}, "/a /a/b /a/b/three /a/one /a/two /ab"},
		{"a folder, by a link in its place", []tar.Header{link("a", "ab")}, "/a /ab"},
		{"nothing, by the same folder", []tar.Header{folder("a/")}, "/a /a/b /a/b/three /a/one /a/two /ab"},
		{"nothing, by what is of the archive", []tar.Header{{Typeflag: tar.TypeXGlobalHeader, Name: "a"}}, "/a /a/b /a/b/three /a/one /a/two /ab"},
	} {
		t.Run(test.name, func(t *testing.T) {
			files, err := over(t, below, layer(t, test.above...))
			if err != nil {
				t.Fatal(err)
			}
			if got := paths(files); got != test.want {
				t.Errorf("the image has %s\nand has to have %s", got, test.want)
			}
		})
	}
}

func TestAPathIsToldAsWhatItIs(t *testing.T) {
	files, err := over(t,
		layer(t, folder("./"), folder("./tools/"), file("./tools/program"), name("/tools/again", "tools/program")),
		layer(t, link("tools/name", "program")))
	if err != nil {
		t.Fatal(err)
	}
	if got := paths(files); got != "/tools /tools/again /tools/name /tools/program" {
		t.Fatalf("the image has %s", got)
	}
	program, again := files["/tools/program"], files["/tools/again"]
	if program.SHA256 != digest.FromString("./tools/program").Encoded() || program.Mode != 0o644 {
		t.Errorf("a file is %+v", program)
	}
	if again.Path = program.Path; again != program {
		t.Errorf("another name of the file is %+v", again)
	}
	if one := files["/tools/name"]; one.Link != "program" || one.SHA256 != "" || one.Mode != fs.ModeSymlink|0o777 {
		t.Errorf("a link is %+v", one)
	}
	if one := files["/tools"]; one.Mode != fs.ModeDir|0o755 {
		t.Errorf("a folder is %+v", one)
	}
}

func TestAFileHasItsHourItsOwnerAndItsAttributes(t *testing.T) {
	one := file("program")
	one.ModTime, one.Uid, one.Gid = time.Unix(1798300080, 0), 12, 34
	one.PAXRecords = map[string]string{"SCHILY.xattr.user.b": "2", "SCHILY.xattr.user.a": "1"}
	files, err := over(t, layer(t, one))
	if err != nil {
		t.Fatal(err)
	}
	if got := files["/program"]; got.Time != 1798300080 || got.Owner != "12:34" || got.More != `user.a="1" user.b="2"` {
		t.Errorf("it is %+v", got)
	}
}

func TestAPathThatLeavesTheRootIsRefused(t *testing.T) {
	for _, header := range []tar.Header{
		file("../outside"), file("a/../../outside"), file("/../outside"), folder(".."),
		name("inside", "../outside"),
	} {
		if files, err := over(t, layer(t, header)); err == nil || !strings.Contains(err.Error(), "leaves the root") {
			t.Errorf("%s gives %v and the error %v", header.Name, files, err)
		}
	}
}

// TestALayerWithNoOneMeaningIsRefused: each one is what the specification
// forbids, or what engines do in two ways. To tell one of them would be a guess.
func TestALayerWithNoOneMeaningIsRefused(t *testing.T) {
	below := layer(t, folder("a"), file("a/one"), file("b"), link("c", "a"))
	for _, test := range []struct {
		name  string
		above []tar.Header
		says  string
	}{
		{"a path twice", []tar.Header{file("a/new"), file("a/new")}, "twice"},
		{"a folder, and a link in its place", []tar.Header{folder("d"), file("d/one"), link("d", "a")}, "twice"},
		{"a file in a file below", []tar.Header{file("b/one")}, "/b, which is no folder"},
		{"a file in a link below", []tar.Header{file("c/one")}, "/c, which is no folder"},
		{"a file in a link of its own", []tar.Header{link("d", "a"), file("d/one")}, "/d, which is no folder"},
		{"a removal in a link below", []tar.Header{file("c/.wh.one")}, "/c, which is no folder"},
		{"all that is in a link below", []tar.Header{file("c/.wh..wh..opq")}, "/c, which is no folder"},
		{"the removal of no name", []tar.Header{file("a/.wh.")}, "removes no file"},
		{"the removal of its folder", []tar.Header{file("a/.wh..")}, "removes no file"},
		{"the removal of the folder above", []tar.Header{file("a/.wh...")}, "removes no file"},
		{"a folder that it removes too", []tar.Header{file(".wh.a"), folder("a")}, "at once"},
		{"a name of nothing", []tar.Header{name("d", "nothing")}, "no file that the layer has"},
		{"a name of a file below", []tar.Header{name("d", "b")}, "no file that the layer has"},
		{"a name of a folder", []tar.Header{folder("d"), name("e", "d")}, "no file that the layer has"},
		{"a kind of no engine", []tar.Header{{Typeflag: 'Z', Name: "d"}}, "no engine"},
		{"a path with no end", []tar.Header{file(strings.Repeat("d/", maxPath/2) + "e")}, "is the most"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if files, err := over(t, below, layer(t, test.above...)); err == nil || !strings.Contains(err.Error(), test.says) {
				t.Errorf("the image has %s, and the error %v has to say %q", paths(files), err, test.says)
			}
		})
	}
}

func TestALayerOfAnotherKindIsRefused(t *testing.T) {
	b := blob{kind: "application/vnd.oci.image.layer.v1.tar+zstd", file: "files_test.go"}
	if err := b.unpack("", nil); err == nil || !strings.Contains(err.Error(), b.kind) {
		t.Errorf("the error is %v", err)
	}
}

// FuzzLayer gives any bytes for a layer. No path that it writes leaves the root.
func FuzzLayer(f *testing.F) {
	f.Add(layer(f, folder("./"), file("a/b"), link("c", "../../d"), file("a/.wh.b"), file(".wh..wh..opq")))
	f.Add(layer(f, file("a"), name("b", "a")))
	f.Add(layer(f, file("../a")))
	f.Add([]byte("no tar"))
	f.Fuzz(func(t *testing.T, above []byte) {
		own, _, err := entries(tar.NewReader(bytes.NewReader(above)))
		if err != nil {
			return
		}
		for name, one := range own {
			if !path.IsAbs(name) || path.Clean(name) != name || name == "/" || one.Path != name {
				t.Errorf("%q is written as %+v", name, one)
			}
		}
	})
}

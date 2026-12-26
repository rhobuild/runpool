// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"archive/tar"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// TestTheArchiveComesBackAsItWas: the folder goes in a tar from the machine that
// compiled it to the one that builds the image.
func TestTheArchiveComesBackAsItWas(t *testing.T) {
	from, archive := t.TempDir(), filepath.Join(t.TempDir(), "tools.tar")
	to := filepath.Join(t.TempDir(), "new", "tools")
	if err := errors.Join(
		os.WriteFile(filepath.Join(from, "program"), []byte("runs"), 0o755),
		os.Symlink("program", filepath.Join(from, "name")),
		os.MkdirAll(filepath.Join(from, "licences", "gcc"), 0o755),
		os.WriteFile(filepath.Join(from, "licences", "gcc", "one"), []byte("text"), 0o644),
		os.MkdirAll(to, 0o755),
		os.WriteFile(filepath.Join(to, "stale"), nil, 0o644),
	); err != nil {
		t.Fatal(err)
	}
	if err := keep(archive, func(to io.Writer) error { return pack(from, to) }); err != nil {
		t.Fatal(err)
	}
	if err := unpack(archive, to); err != nil {
		t.Fatal(err)
	}
	program, err := os.Stat(filepath.Join(to, "program"))
	if err != nil || program.Mode()&0o111 != 0o111 || program.Size() != 4 {
		t.Errorf("the program is %v, %v", program, err)
	}
	if link, err := os.Readlink(filepath.Join(to, "name")); err != nil || link != "program" {
		t.Errorf("its name is of %q, %v", link, err)
	}
	if text, err := os.ReadFile(filepath.Join(to, "licences", "gcc", "one")); err != nil || string(text) != "text" {
		t.Errorf("the licence is %q, %v", text, err)
	}
	if _, err := os.Stat(filepath.Join(to, "stale")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a file of before is still there: %v", err)
	}
}

func TestAnArchiveWritesNothingOutsideItsFolder(t *testing.T) {
	for name, headers := range map[string][]tar.Header{
		"a path that goes up": {{Name: "../out", Typeflag: tar.TypeReg}},
		"a whole path":        {{Name: "/out", Typeflag: tar.TypeReg}},
		"a link that leaves":  {{Name: "way", Typeflag: tar.TypeSymlink, Linkname: ".."}, {Name: "way/out", Typeflag: tar.TypeReg}},
		"another kind":        {{Name: "out", Typeflag: tar.TypeFifo}},
	} {
		folder := t.TempDir()
		archive := filepath.Join(folder, "one.tar")
		if err := keep(archive, func(to io.Writer) error {
			all := tar.NewWriter(to)
			var err error
			for _, header := range headers {
				header.Mode = 0o644
				err = errors.Join(err, all.WriteHeader(&header))
			}
			return errors.Join(err, all.Close())
		}); err != nil {
			t.Fatal(err)
		}
		if err := unpack(archive, filepath.Join(folder, "tools")); err == nil {
			t.Errorf("%s is taken", name)
		}
		if _, err := os.Lstat(filepath.Join(folder, "out")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s wrote outside: %v", name, err)
		}
	}
}

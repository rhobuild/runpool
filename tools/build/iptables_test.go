// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"archive/tar"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
)

// TestTheArchiveKeepsTheNamesAndTheRightToRun: without the links the program
// has no name that it knows, and without the right nobody runs it.
func TestTheArchiveKeepsTheNamesAndTheRightToRun(t *testing.T) {
	folder, archive := t.TempDir(), filepath.Join(t.TempDir(), "new", "tools.tar")
	if err := errors.Join(
		os.WriteFile(filepath.Join(folder, "program"), []byte("runs"), 0o755),
		os.Symlink("program", filepath.Join(folder, "name")),
		os.Mkdir(filepath.Join(folder, "licences"), 0o755),
		os.WriteFile(filepath.Join(folder, "licences", "one"), nil, 0o644),
	); err != nil {
		t.Fatal(err)
	}
	if err := keep(archive, func(to io.Writer) error { return pack(folder, to) }); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	found := map[string]*tar.Header{}
	for all := tar.NewReader(file); ; {
		header, err := all.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		found[header.Name] = header
	}
	if one := found["program"]; one == nil || one.Mode&0o111 != 0o111 || one.Size != 4 {
		t.Errorf("the program is %+v", one)
	}
	if one := found["name"]; one == nil || one.Typeflag != tar.TypeSymlink || one.Linkname != "program" {
		t.Errorf("its name is %+v", one)
	}
	if one := found["licences/one"]; one == nil || one.Mode&0o111 != 0 {
		t.Errorf("a licence is %+v", one)
	}
}

func TestOnlyAPullIsTriedAgain(t *testing.T) {
	t.Setenv("PATH", "") // so there is no docker, and each try fails
	synctest.Test(t, func(t *testing.T) {
		for verb, tried := range map[string]bool{"pull": true, "exec": false} {
			if _, err := docker(t.Context(), verb); err == nil || strings.Contains(err.Error(), "after 3 tries") != tried {
				t.Errorf("docker %s: the error is %v", verb, err)
			}
		}
	})
}

func TestAFileThatIsNotWholeIsNotKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pack")
	broken := errors.New("a source is missing")
	err := keep(path, func(to io.Writer) error {
		_, err := io.WriteString(to, "half of it")
		return errors.Join(err, broken)
	})
	if !errors.Is(err, broken) {
		t.Errorf("the error is %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a file is there, %v", err)
	}
}
